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
	_, ok := transitions[s]
	return ok
}

// transitions — куда можно перевести заявку из каждого статуса.
// assigned → assigned — переназначение на другого курьера;
// assigned → created — снять курьера.
var transitions = map[string][]string{
	StatusCreated:   {StatusAssigned, StatusCancelled},
	StatusAssigned:  {StatusAssigned, StatusPickedUp, StatusCreated, StatusCancelled},
	StatusPickedUp:  {StatusInTransit, StatusFailed, StatusCancelled},
	StatusInTransit: {StatusDelivered, StatusFailed},
	StatusDelivered: {},
	StatusFailed:    {},
	StatusCancelled: {},
}

// courierTransitions — переходы, доступные самому курьеру с телефона.
// created → assigned — курьер сам берёт свободный заказ (см. ChangeStatus).
var courierTransitions = map[string][]string{
	StatusCreated:   {StatusAssigned},
	StatusAssigned:  {StatusPickedUp},
	StatusPickedUp:  {StatusInTransit, StatusFailed},
	StatusInTransit: {StatusDelivered, StatusFailed},
}

// clientTransitions — клиент может отменить свой заказ, пока его не взял курьер.
var clientTransitions = map[string][]string{
	StatusCreated: {StatusCancelled},
}

// ClientNextStatuses — статусы, в которые клиент может перевести свой заказ.
func ClientNextStatuses(from string) []string {
	return append([]string{}, clientTransitions[from]...)
}

func allowed(m map[string][]string, from, to string) bool {
	for _, s := range m[from] {
		if s == to {
			return true
		}
	}
	return false
}

// CourierNextStatuses — статусы, в которые курьер может перевести свою заявку.
func CourierNextStatuses(from string) []string {
	return append([]string{}, courierTransitions[from]...)
}

// NextStatuses возвращает статусы, в которые можно перевести заявку.
func NextStatuses(from string) []string {
	return append([]string{}, transitions[from]...)
}

func CanTransition(from, to string) bool {
	return allowed(transitions, from, to)
}

// IsFinal — заявка закрыта, менять её нельзя.
func IsFinal(status string) bool {
	return len(transitions[status]) == 0
}

var (
	ErrNotFound          = errors.New("order not found")
	ErrFinal             = errors.New("order is closed")
	ErrInvalidTransition = errors.New("invalid status transition")
	ErrCourierRequired   = errors.New("courier is required")
	ErrCourierNotFound   = errors.New("courier not found")
	ErrCourierInactive   = errors.New("courier is inactive")
	ErrReasonRequired    = errors.New("reason is required")
	// ErrAlreadyTaken — заказ уже взял другой курьер (или его назначил диспетчер).
	ErrAlreadyTaken = errors.New("order is already taken")
)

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

	Comment     string  `json:"comment"`
	CourierID   *int64  `json:"courier_id"`
	CourierName *string `json:"courier_name"`
	// ClientID — клиент, оформивший заказ сам; nil — заказ создал диспетчер.
	ClientID   *int64    `json:"client_id"`
	ClientName *string   `json:"client_name"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`

	// NextStatuses — допустимые следующие статусы (для интерфейса).
	NextStatuses []string `json:"next_statuses"`
}

// Fields — редактируемые поля заявки; координаты уже найдены геокодером.
type Fields struct {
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
	// ClientID — клиент, оформляющий заказ сам (только при создании).
	ClientID *int64
}

// HistoryEntry — запись истории статусов.
type HistoryEntry struct {
	ID          int64     `json:"id"`
	FromStatus  *string   `json:"from_status"`
	ToStatus    string    `json:"to_status"`
	CourierID   *int64    `json:"courier_id"`
	CourierName *string   `json:"courier_name"`
	Comment     string    `json:"comment"`
	CreatedAt   time.Time `json:"created_at"`
}

type Store struct {
	pool *pgxpool.Pool
	// OnStatus вызывается в транзакции создания заявки (from = "") и каждой смены статуса,
	// с заявкой уже в новом статусе. Ошибка откатывает всю операцию.
	OnStatus func(ctx context.Context, tx pgx.Tx, from string, o Order) error
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const selectOrder = `SELECT o.id, o.tracking_code, o.status,
	o.sender_name, o.sender_phone, o.pickup_address, o.pickup_lat, o.pickup_lon,
	o.recipient_name, o.recipient_phone, o.delivery_address, o.delivery_lat, o.delivery_lon,
	o.comment, o.courier_id, c.full_name, o.client_id, u.full_name, o.created_at, o.updated_at
	FROM orders o LEFT JOIN couriers c ON c.id = o.courier_id LEFT JOIN users u ON u.id = o.client_id`

func scan(row pgx.Row) (Order, error) {
	var o Order
	err := row.Scan(&o.ID, &o.TrackingCode, &o.Status,
		&o.SenderName, &o.SenderPhone, &o.PickupAddress, &o.PickupLat, &o.PickupLon,
		&o.RecipientName, &o.RecipientPhone, &o.DeliveryAddress, &o.DeliveryLat, &o.DeliveryLon,
		&o.Comment, &o.CourierID, &o.CourierName, &o.ClientID, &o.ClientName, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	o.NextStatuses = NextStatuses(o.Status)
	return o, err
}

// querier — общее у пула и транзакции.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func get(ctx context.Context, q querier, id int64) (Order, error) {
	return scan(q.QueryRow(ctx, selectOrder+` WHERE o.id = $1`, id))
}

// Create сохраняет заявку со статусом created и пишет первую запись истории статусов.
func (s *Store) Create(ctx context.Context, f Fields) (Order, error) {
	for attempt := 0; ; attempt++ {
		o, err := s.create(ctx, f, newTrackingCode())
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "orders_tracking_code_key" && attempt < 5 {
			continue // совпал код отслеживания — пробуем другой
		}
		return o, err
	}
}

func (s *Store) create(ctx context.Context, f Fields, code string) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO orders (tracking_code, status,
			sender_name, sender_phone, pickup_address, pickup_lat, pickup_lon,
			recipient_name, recipient_phone, delivery_address, delivery_lat, delivery_lon,
			comment, client_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING id`,
		code, StatusCreated,
		f.SenderName, f.SenderPhone, f.PickupAddress, f.PickupLat, f.PickupLon,
		f.RecipientName, f.RecipientPhone, f.DeliveryAddress, f.DeliveryLat, f.DeliveryLon,
		f.Comment, f.ClientID).Scan(&id)
	if err != nil {
		return Order{}, fmt.Errorf("insert order: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO order_status_history (order_id, from_status, to_status) VALUES ($1, NULL, $2)`,
		id, StatusCreated); err != nil {
		return Order{}, fmt.Errorf("insert status history: %w", err)
	}
	o, err := get(ctx, tx, id)
	if err != nil {
		return Order{}, err
	}
	if err := s.onStatus(ctx, tx, "", o); err != nil {
		return Order{}, err
	}
	return o, tx.Commit(ctx)
}

func (s *Store) onStatus(ctx context.Context, tx pgx.Tx, from string, o Order) error {
	if s.OnStatus == nil {
		return nil
	}
	if err := s.OnStatus(ctx, tx, from, o); err != nil {
		return fmt.Errorf("status hook: %w", err)
	}
	return nil
}

// Update меняет данные заявки. Закрытую заявку менять нельзя (ErrFinal).
func (s *Store) Update(ctx context.Context, id int64, f Fields) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	status, err := lockStatus(ctx, tx, id)
	if err != nil {
		return Order{}, err
	}
	if IsFinal(status) {
		return Order{}, ErrFinal
	}

	if _, err := tx.Exec(ctx, `
		UPDATE orders SET
			sender_name = $2, sender_phone = $3, pickup_address = $4, pickup_lat = $5, pickup_lon = $6,
			recipient_name = $7, recipient_phone = $8, delivery_address = $9, delivery_lat = $10, delivery_lon = $11,
			comment = $12, updated_at = now()
		WHERE id = $1`,
		id, f.SenderName, f.SenderPhone, f.PickupAddress, f.PickupLat, f.PickupLon,
		f.RecipientName, f.RecipientPhone, f.DeliveryAddress, f.DeliveryLat, f.DeliveryLon,
		f.Comment); err != nil {
		return Order{}, fmt.Errorf("update order: %w", err)
	}
	o, err := get(ctx, tx, id)
	if err != nil {
		return Order{}, err
	}
	return o, tx.Commit(ctx)
}

// StatusChange — смена статуса. CourierID обязателен для перехода в assigned.
type StatusChange struct {
	Status    string
	CourierID *int64
	Comment   string
	// AsCourier — статус меняет сам курьер: заявка должна быть на нём,
	// доступны только courierTransitions, для failed нужна причина в Comment.
	// Переход в assigned — курьер берёт свободный заказ себе: заказ должен быть в created
	// без курьера, иначе ErrAlreadyTaken. Строка заказа блокируется, поэтому из двух
	// одновременных попыток взять заказ успешна только одна.
	AsCourier *int64
	// AsClient — статус меняет клиент: только свой заказ и только clientTransitions.
	AsClient *int64
}

// ChangeStatus переводит заявку в новый статус и пишет запись в историю.
// Переход в assigned назначает курьера, assigned → created снимает его.
func (s *Store) ChangeStatus(ctx context.Context, id int64, ch StatusChange) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	var from string
	var orderCourier, orderClient *int64
	err = tx.QueryRow(ctx, `SELECT status, courier_id, client_id FROM orders WHERE id = $1 FOR UPDATE`, id).
		Scan(&from, &orderCourier, &orderClient)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	switch {
	case ch.AsCourier != nil && ch.Status == StatusAssigned:
		// Курьер берёт заказ: только свободный.
		if from != StatusCreated || orderCourier != nil {
			if from == StatusCancelled {
				return Order{}, ErrFinal
			}
			return Order{}, ErrAlreadyTaken
		}
		ch.CourierID = ch.AsCourier
	case ch.AsCourier != nil:
		// Чужая заявка для курьера не существует.
		if orderCourier == nil || *orderCourier != *ch.AsCourier {
			return Order{}, ErrNotFound
		}
		if ch.Status == StatusFailed && ch.Comment == "" {
			return Order{}, ErrReasonRequired
		}
	case ch.AsClient != nil:
		if orderClient == nil || *orderClient != *ch.AsClient {
			return Order{}, ErrNotFound
		}
	}
	if IsFinal(from) {
		return Order{}, ErrFinal
	}
	if !CanTransition(from, ch.Status) ||
		(ch.AsCourier != nil && !allowed(courierTransitions, from, ch.Status)) ||
		(ch.AsClient != nil && !allowed(clientTransitions, from, ch.Status)) {
		return Order{}, ErrInvalidTransition
	}

	switch ch.Status {
	case StatusAssigned:
		if ch.CourierID == nil {
			return Order{}, ErrCourierRequired
		}
		var active bool
		err := tx.QueryRow(ctx, `SELECT is_active FROM couriers WHERE id = $1 FOR SHARE`, *ch.CourierID).Scan(&active)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return Order{}, ErrCourierNotFound
		case err != nil:
			return Order{}, err
		case !active:
			return Order{}, ErrCourierInactive
		}
		_, err = tx.Exec(ctx, `UPDATE orders SET status = $2, courier_id = $3, updated_at = now() WHERE id = $1`,
			id, ch.Status, *ch.CourierID)
		if err != nil {
			return Order{}, err
		}
	case StatusCreated:
		if _, err := tx.Exec(ctx, `UPDATE orders SET status = $2, courier_id = NULL, updated_at = now() WHERE id = $1`,
			id, ch.Status); err != nil {
			return Order{}, err
		}
	default:
		if _, err := tx.Exec(ctx, `UPDATE orders SET status = $2, updated_at = now() WHERE id = $1`,
			id, ch.Status); err != nil {
			return Order{}, err
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO order_status_history (order_id, from_status, to_status, courier_id, comment)
		SELECT id, $2, status, courier_id, $3 FROM orders WHERE id = $1`,
		id, from, ch.Comment); err != nil {
		return Order{}, fmt.Errorf("insert status history: %w", err)
	}

	o, err := get(ctx, tx, id)
	if err != nil {
		return Order{}, err
	}
	if err := s.onStatus(ctx, tx, from, o); err != nil {
		return Order{}, err
	}
	return o, tx.Commit(ctx)
}

func lockStatus(ctx context.Context, tx pgx.Tx, id int64) (string, error) {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return status, err
}

// ListFilter — фильтр списка заявок. Пустые поля не фильтруют.
type ListFilter struct {
	Status    string
	CourierID int64
	ClientID  int64
	// Available — свободные заказы: в статусе created и без курьера.
	Available bool
	// Active — только незакрытые заявки (не delivered, failed, cancelled).
	Active bool
	// Closed — только закрытые заявки.
	Closed bool
	Limit  int
}

// List возвращает заявки, новые первыми.
func (s *Store) List(ctx context.Context, f ListFilter) ([]Order, error) {
	rows, err := s.pool.Query(ctx, selectOrder+`
		WHERE ($1 = '' OR o.status = $1)
		  AND ($2 = 0 OR o.courier_id = $2)
		  AND (NOT $3 OR o.status NOT IN ('delivered', 'failed', 'cancelled'))
		  AND (NOT $4 OR o.status IN ('delivered', 'failed', 'cancelled'))
		  AND ($6 = 0 OR o.client_id = $6)
		  AND (NOT $7 OR (o.status = 'created' AND o.courier_id IS NULL))
		ORDER BY
		  CASE WHEN $7 THEN o.created_at END ASC,
		  CASE WHEN $4 THEN o.updated_at ELSE o.created_at END DESC, o.id DESC
		LIMIT $5`, f.Status, f.CourierID, f.Active, f.Closed, f.Limit, f.ClientID, f.Available)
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

// GetByTrackingCode ищет заявку по коду отслеживания (без учёта регистра).
func (s *Store) GetByTrackingCode(ctx context.Context, code string) (Order, error) {
	return scan(s.pool.QueryRow(ctx, selectOrder+` WHERE o.tracking_code = upper($1)`, code))
}

func (s *Store) Get(ctx context.Context, id int64) (Order, error) {
	return get(ctx, s.pool, id)
}

// History возвращает историю статусов заявки, старые записи первыми.
func (s *Store) History(ctx context.Context, id int64) ([]HistoryEntry, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT h.id, h.from_status, h.to_status, h.courier_id, c.full_name, h.comment, h.created_at
		FROM order_status_history h LEFT JOIN couriers c ON c.id = h.courier_id
		WHERE h.order_id = $1
		ORDER BY h.created_at, h.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []HistoryEntry{}
	for rows.Next() {
		var h HistoryEntry
		if err := rows.Scan(&h.ID, &h.FromStatus, &h.ToStatus, &h.CourierID, &h.CourierName, &h.Comment, &h.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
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
