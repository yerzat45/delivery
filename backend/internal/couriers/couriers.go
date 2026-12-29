// Package couriers хранит курьеров в PostgreSQL.
package couriers

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound       = errors.New("courier not found")
	ErrPhoneTaken     = errors.New("phone is already used")
	ErrHasActiveOrder = errors.New("courier has active orders")
)

type Courier struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
	Phone    string `json:"phone"`
	IsActive bool   `json:"is_active"`
	// ActiveOrders — сколько незакрытых заявок сейчас на курьере.
	ActiveOrders int `json:"active_orders"`
	// HasAccount — курьеру задан пароль для входа в мобильную часть.
	HasAccount bool      `json:"has_account"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const selectCourier = `SELECT c.id, c.full_name, c.phone, c.is_active,
	(SELECT count(*) FROM orders o WHERE o.courier_id = c.id
		AND o.status IN ('assigned', 'picked_up', 'in_transit')),
	EXISTS (SELECT 1 FROM users u WHERE u.courier_id = c.id AND u.is_active),
	c.created_at, c.updated_at
	FROM couriers c`

func scan(row pgx.Row) (Courier, error) {
	var c Courier
	err := row.Scan(&c.ID, &c.FullName, &c.Phone, &c.IsActive, &c.ActiveOrders, &c.HasAccount, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Courier{}, ErrNotFound
	}
	return c, err
}

func isPhoneTaken(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "couriers_phone_key"
}

// List возвращает курьеров по имени; activeOnly — только работающих.
func (s *Store) List(ctx context.Context, activeOnly bool) ([]Courier, error) {
	rows, err := s.pool.Query(ctx, selectCourier+`
		WHERE NOT $1 OR c.is_active
		ORDER BY c.is_active DESC, c.full_name, c.id`, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Courier{}
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) Get(ctx context.Context, id int64) (Courier, error) {
	return scan(s.pool.QueryRow(ctx, selectCourier+` WHERE c.id = $1`, id))
}

func (s *Store) Create(ctx context.Context, fullName, phone string) (Courier, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO couriers (full_name, phone) VALUES ($1, $2) RETURNING id`, fullName, phone).Scan(&id)
	if isPhoneTaken(err) {
		return Courier{}, ErrPhoneTaken
	}
	if err != nil {
		return Courier{}, err
	}
	return s.Get(ctx, id)
}

// Update — изменение курьера; nil-поля не меняются.
// Отключить курьера с незакрытыми заявками нельзя (ErrHasActiveOrder).
type Update struct {
	FullName *string
	Phone    *string
	IsActive *bool
}

func (s *Store) Update(ctx context.Context, id int64, u Update) (Courier, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Courier{}, err
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT true FROM couriers WHERE id = $1 FOR UPDATE`, id).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return Courier{}, ErrNotFound
	} else if err != nil {
		return Courier{}, err
	}

	if u.IsActive != nil && !*u.IsActive {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM orders WHERE courier_id = $1
			AND status IN ('assigned', 'picked_up', 'in_transit')`, id).Scan(&n); err != nil {
			return Courier{}, err
		}
		if n > 0 {
			return Courier{}, ErrHasActiveOrder
		}
	}

	_, err = tx.Exec(ctx, `UPDATE couriers SET
			full_name = COALESCE($2, full_name),
			phone = COALESCE($3, phone),
			is_active = COALESCE($4, is_active),
			updated_at = now()
		WHERE id = $1`, id, u.FullName, u.Phone, u.IsActive)
	if isPhoneTaken(err) {
		return Courier{}, ErrPhoneTaken
	}
	if err != nil {
		return Courier{}, err
	}
	// Логин курьера — его телефон: меняем вместе с телефоном.
	if u.Phone != nil {
		_, err = tx.Exec(ctx, `UPDATE users SET login = $2, updated_at = now() WHERE courier_id = $1`, id, *u.Phone)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Courier{}, ErrPhoneTaken
		}
		if err != nil {
			return Courier{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Courier{}, err
	}
	return s.Get(ctx, id)
}
