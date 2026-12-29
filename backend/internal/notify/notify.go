// Package notify готовит уведомления получателю и отправляет их в WhatsApp через ChatApp.
//
// Уведомления пишутся в таблицу notifications в транзакции смены статуса (Enqueue),
// поэтому смена статуса и уведомление сохраняются вместе или не сохраняются вовсе.
// Канал web сразу считается доставленным — его показывает страница /track/:код.
// Канал whatsapp отправляет Worker.
package notify

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yerzat45/delivery/backend/internal/orders"
)

const (
	ChannelWeb      = "web"
	ChannelWhatsApp = "whatsapp"
)

// Notifier ставит уведомления в очередь.
type Notifier struct {
	// PublicURL — адрес сервиса для ссылки отслеживания, например https://tms.example.com.
	PublicURL string
}

// TrackURL — ссылка на страницу отслеживания заявки; пустая, если PublicURL не задан.
func (n *Notifier) TrackURL(code string) string {
	if n.PublicURL == "" {
		return ""
	}
	return strings.TrimRight(n.PublicURL, "/") + "/track/" + code
}

// whatsAppEvents — о каких статусах пишем в WhatsApp. Остальные видны только на странице отслеживания,
// чтобы не засыпать получателя сообщениями.
var whatsAppEvents = map[string]bool{
	orders.StatusCreated:   true,
	orders.StatusInTransit: true,
	orders.StatusDelivered: true,
	orders.StatusFailed:    true,
	orders.StatusCancelled: true,
}

// Message — текст уведомления о переходе from → o.Status; пустой — уведомлять не нужно.
func (n *Notifier) Message(from string, o orders.Order) string {
	name := firstName(o.RecipientName)
	hello := "Здравствуйте!"
	if name != "" {
		hello = "Здравствуйте, " + name + "!"
	}
	link := ""
	if u := n.TrackURL(o.TrackingCode); u != "" {
		link = " Отслеживать: " + u
	}
	courier := "Курьер"
	if o.CourierName != nil && firstName(*o.CourierName) != "" {
		courier = "Курьер " + firstName(*o.CourierName)
	}

	switch o.Status {
	case orders.StatusCreated:
		if from != "" {
			return "" // курьера сняли — для получателя ничего не изменилось
		}
		return fmt.Sprintf("%s Для вас оформлена доставка №%d по адресу %s. Код отслеживания %s.%s",
			hello, o.ID, o.DeliveryAddress, o.TrackingCode, link)
	case orders.StatusAssigned:
		if from == orders.StatusAssigned {
			return fmt.Sprintf("На доставку №%d назначен другой курьер.", o.ID)
		}
		return fmt.Sprintf("%s назначен на доставку №%d.", courier, o.ID)
	case orders.StatusPickedUp:
		return fmt.Sprintf("%s забрал отправление №%d у отправителя.", courier, o.ID)
	case orders.StatusInTransit:
		return fmt.Sprintf("%s %s уже везёт доставку №%d по адресу %s.%s",
			hello, courier, o.ID, o.DeliveryAddress, link)
	case orders.StatusDelivered:
		return fmt.Sprintf("Доставка №%d вручена. Спасибо!", o.ID)
	case orders.StatusFailed:
		return fmt.Sprintf("%s Не удалось вручить доставку №%d. Мы свяжемся с вами, чтобы договориться о новой попытке.", hello, o.ID)
	case orders.StatusCancelled:
		return fmt.Sprintf("Доставка №%d отменена.", o.ID)
	}
	return ""
}

func firstName(full string) string {
	f := strings.Fields(full)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// Enqueue — хук orders.Store.OnStatus: пишет web-уведомление и ставит WhatsApp в очередь.
func (n *Notifier) Enqueue(ctx context.Context, tx pgx.Tx, from string, o orders.Order) error {
	text := n.Message(from, o)
	if text == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO notifications (order_id, channel, event, recipient, text, state, sent_at)
		VALUES ($1, 'web', $2, '', $3, 'sent', now())`, o.ID, o.Status, text); err != nil {
		return fmt.Errorf("insert web notification: %w", err)
	}
	if !whatsAppEvents[o.Status] {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO notifications (order_id, channel, event, recipient, text, state)
		VALUES ($1, 'whatsapp', $2, $3, $4, 'queued')`, o.ID, o.Status, o.RecipientPhone, text); err != nil {
		return fmt.Errorf("insert whatsapp notification: %w", err)
	}
	return nil
}

// Notification — запись журнала уведомлений.
type Notification struct {
	ID        int64      `json:"id"`
	Channel   string     `json:"channel"`
	Event     string     `json:"event"`
	Recipient string     `json:"recipient"`
	Text      string     `json:"text"`
	State     string     `json:"state"`
	Attempts  int        `json:"attempts"`
	LastError string     `json:"last_error"`
	CreatedAt time.Time  `json:"created_at"`
	SentAt    *time.Time `json:"sent_at"`
}

// List возвращает уведомления заявки, старые первыми; channel = "" — все каналы.
func List(ctx context.Context, pool *pgxpool.Pool, orderID int64, channel string) ([]Notification, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, channel, event, recipient, text, state, attempts, last_error, created_at, sent_at
		FROM notifications
		WHERE order_id = $1 AND ($2 = '' OR channel = $2)
		ORDER BY created_at, id`, orderID, channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Notification{}
	for rows.Next() {
		var x Notification
		if err := rows.Scan(&x.ID, &x.Channel, &x.Event, &x.Recipient, &x.Text, &x.State,
			&x.Attempts, &x.LastError, &x.CreatedAt, &x.SentAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
