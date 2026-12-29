// Package orders хранит заявки на доставку в PostgreSQL.
package orders

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Коды статусов заявки (см. docs/TZ.md).
const (
	StatusCreated   = "created"
	StatusAssigned  = "assigned"
	StatusPickedUp  = "picked_up"
	StatusInTransit = "in_transit"
	StatusDelivered = "delivered"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

var Statuses = []string{
	StatusCreated, StatusAssigned, StatusPickedUp, StatusInTransit,
	StatusDelivered, StatusFailed, StatusCancelled,
}

func ValidStatus(s string) bool {
	for _, v := range Statuses {
		if v == s {
			return true
		}
	}
	return false
}

var ErrNotFound = errors.New("order not found")

type Order struct {
	ID           int64  `json:"id"`
	TrackingCode string `json:"tracking_code"`
	Status       string `json:"status"`

	SenderName    string   `json:"sender_name"`
	SenderPhone   string   `json:"sender_phone"`
	PickupAddress string   `json:"pickup_address"`
	PickupLat     *float64 `json:"pickup_lat"`
	PickupLon     *float64 `json:"pickup_lon"`

	RecipientName   string   `json:"recipient_name"`
	RecipientPhone  string   `json:"recipient_phone"`
	DeliveryAddress string   `json:"delivery_address"`
	DeliveryLat     *float64 `json:"delivery_lat"`
	DeliveryLon     *float64 `json:"delivery_lon"`

	Comment   string    `json:"comment"`
	CourierID *int64    `json:"courier_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NewOrder — данные новой заявки; координаты уже найдены геокодером.
type NewOrder struct {
	SenderName      string
	SenderPhone     string
	PickupAddress   string
	PickupLat       float64
	PickupLon       float64
	RecipientName   string
	RecipientPhone  string
	DeliveryAddress string
	DeliveryLat     float64
	DeliveryLon     float64
	Comment         string
}

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const columns = `id, tracking_code, status,
	sender_name, sender_phone, pickup_address, pickup_lat, pickup_lon,
	recipient_name, recipient_phone, delivery_address, delivery_lat, delivery_lon,
	comment, courier_id, created_at, updated_at`

func scan(row pgx.Row) (Order, error) {
	var o Order
	err := row.Scan(&o.ID, &o.TrackingCode, &o.Status,
		&o.SenderName, &o.SenderPhone, &o.PickupAddress, &o.PickupLat, &o.PickupLon,
		&o.RecipientName, &o.RecipientPhone, &o.DeliveryAddress, &o.DeliveryLat, &o.DeliveryLon,
		&o.Comment, &o.CourierID, &o.CreatedAt, &o.UpdatedAt)
	return o, err
}

// Create сохраняет заявку со статусом created и пишет первую запись истории статусов.
func (s *Store) Create(ctx context.Context, n NewOrder) (Order, error) {
	for attempt := 0; ; attempt++ {
		o, err := s.create(ctx, n, newTrackingCode())
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "orders_tracking_code_key" && attempt < 5 {
			continue // совпал код отслеживания — пробуем другой
		}
		return o, err
	}
}

func (s *Store) create(ctx context.Context, n NewOrder, code string) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	o, err := scan(tx.QueryRow(ctx, `
		INSERT INTO orders (tracking_code, status,
			sender_name, sender_phone, pickup_address, pickup_lat, pickup_lon,
			recipient_name, recipient_phone, delivery_address, delivery_lat, delivery_lon,
			comment)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING `+columns,
		code, StatusCreated,
		n.SenderName, n.SenderPhone, n.PickupAddress, n.PickupLat, n.PickupLon,
		n.RecipientName, n.RecipientPhone, n.DeliveryAddress, n.DeliveryLat, n.DeliveryLon,
		n.Comment))
	if err != nil {
		return Order{}, fmt.Errorf("insert order: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO order_status_history (order_id, from_status, to_status) VALUES ($1, NULL, $2)`,
		o.ID, StatusCreated); err != nil {
		return Order{}, fmt.Errorf("insert status history: %w", err)
	}
	return o, tx.Commit(ctx)
}

// List возвращает заявки, новые первыми. Пустой status — все статусы.
func (s *Store) List(ctx context.Context, status string, limit int) ([]Order, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+columns+` FROM orders
		WHERE $1 = '' OR status = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Order{}
	for rows.Next() {
		o, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) Get(ctx context.Context, id int64) (Order, error) {
	o, err := scan(s.pool.QueryRow(ctx, `SELECT `+columns+` FROM orders WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	return o, err
}

// Алфавит кода отслеживания: без похожих символов (0/O, 1/I/L).
const codeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

func newTrackingCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b)
}
