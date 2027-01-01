package couriers

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// LocationMaxAge — точка старше этого не показывается: курьер закрыл страницу или пропала связь.
const LocationMaxAge = 15 * time.Minute

// Location — последняя геопозиция курьера.
type Location struct {
	CourierID   int64     `json:"courier_id"`
	CourierName string    `json:"courier_name"`
	Lat         float64   `json:"lat"`
	Lon         float64   `json:"lon"`
	Accuracy    *float64  `json:"accuracy,omitempty"` // точность в метрах, как её дал браузер
	RecordedAt  time.Time `json:"recorded_at"`
}

// SaveLocation запоминает точку курьера, если у него есть забранный заказ или заказ в пути, и возвращает true.
// Иначе точка не нужна: прежняя удаляется, возвращается false.
func (s *Store) SaveLocation(ctx context.Context, courierID int64, lat, lon float64, accuracy *float64) (bool, error) {
	var delivering bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE courier_id = $1
		AND status IN ('picked_up', 'in_transit'))`, courierID).Scan(&delivering)
	if err != nil {
		return false, err
	}
	if !delivering {
		_, err = s.pool.Exec(ctx, `DELETE FROM courier_locations WHERE courier_id = $1`, courierID)
		return false, err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO courier_locations (courier_id, lat, lon, accuracy, recorded_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (courier_id) DO UPDATE
		SET lat = EXCLUDED.lat, lon = EXCLUDED.lon, accuracy = EXCLUDED.accuracy, recorded_at = EXCLUDED.recorded_at`,
		courierID, lat, lon, accuracy)
	return err == nil, err
}

const selectLocation = `SELECT l.courier_id, c.full_name, l.lat, l.lon, l.accuracy, l.recorded_at
	FROM courier_locations l JOIN couriers c ON c.id = l.courier_id
	WHERE c.is_active AND l.recorded_at > now() - make_interval(secs => $1)`

func scanLocation(row pgx.Row) (Location, error) {
	var l Location
	err := row.Scan(&l.CourierID, &l.CourierName, &l.Lat, &l.Lon, &l.Accuracy, &l.RecordedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Location{}, ErrNotFound
	}
	return l, err
}

// LocationOf — свежая точка курьера (не старше LocationMaxAge); ErrNotFound, если её нет.
func (s *Store) LocationOf(ctx context.Context, courierID int64) (Location, error) {
	return scanLocation(s.pool.QueryRow(ctx, selectLocation+` AND l.courier_id = $2`, LocationMaxAge.Seconds(), courierID))
}

// Locations — свежие точки всех активных курьеров, для карты диспетчера.
func (s *Store) Locations(ctx context.Context) ([]Location, error) {
	rows, err := s.pool.Query(ctx, selectLocation+` ORDER BY c.full_name`, LocationMaxAge.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Location{}
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

// ForgetLocationIfIdle удаляет точку курьера, если забранных заказов и заказов в пути у него больше нет.
func (s *Store) ForgetLocationIfIdle(ctx context.Context, courierID int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM courier_locations WHERE courier_id = $1 AND NOT EXISTS (
		SELECT 1 FROM orders WHERE courier_id = $1 AND status IN ('picked_up', 'in_transit'))`, courierID)
	return err
}
