package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yerzat45/delivery/backend/internal/notify"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

type trackAPI struct {
	pool   *pgxpool.Pool
	orders *orders.Store
	live   *liveAPI
}

type trackEvent struct {
	Status string    `json:"status"`
	At     time.Time `json:"at"`
}

type trackMessage struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// trackResponse — то, что видит получатель по коду: без телефонов и данных отправителя.
type trackResponse struct {
	TrackingCode    string         `json:"tracking_code"`
	OrderID         int64          `json:"order_id"`
	Status          string         `json:"status"`
	RecipientName   string         `json:"recipient_name"` // только имя
	DeliveryAddress string         `json:"delivery_address"`
	CourierName     string         `json:"courier_name"` // только имя, пока заявка в работе
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	Timeline        []trackEvent   `json:"timeline"`
	Messages        []trackMessage `json:"messages"`
	// Courier — где курьер и сколько осталось, только пока заказ в пути (до этого точка курьера
	// могла бы выдать адрес отправителя).
	Courier *liveTracking `json:"courier"`
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}

// get — GET /api/track/{code}: публичная страница отслеживания.
func (a *trackAPI) get(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(chi.URLParam(r, "code"))
	if code == "" || len(code) > 32 {
		writeError(w, http.StatusNotFound, "Доставка не найдена", nil)
		return
	}
	o, err := a.orders.GetByTrackingCode(r.Context(), code)
	if errors.Is(err, orders.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Доставка не найдена", nil)
		return
	}
	if err != nil {
		(&ordersAPI{}).storeFailed(w, "track", err)
		return
	}

	resp := trackResponse{
		TrackingCode: o.TrackingCode, OrderID: o.ID, Status: o.Status,
		RecipientName: firstWord(o.RecipientName), DeliveryAddress: o.DeliveryAddress,
		CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
		Timeline: []trackEvent{}, Messages: []trackMessage{},
	}
	if o.CourierName != nil && !orders.IsFinal(o.Status) {
		resp.CourierName = firstWord(*o.CourierName)
	}

	h, err := a.orders.History(r.Context(), o.ID)
	if err != nil {
		slog.Error("track history", "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
		return
	}
	for _, e := range h {
		// Переназначение и снятие курьера получателю не показываем.
		if n := len(resp.Timeline); n > 0 && resp.Timeline[n-1].Status == e.ToStatus {
			continue
		}
		if e.FromStatus != nil && e.ToStatus == orders.StatusCreated {
			continue
		}
		resp.Timeline = append(resp.Timeline, trackEvent{Status: e.ToStatus, At: e.CreatedAt})
	}

	msgs, err := notify.List(r.Context(), a.pool, o.ID, notify.ChannelWeb)
	if err != nil {
		slog.Error("track messages", "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
		return
	}
	for _, m := range msgs {
		resp.Messages = append(resp.Messages, trackMessage{Text: m.Text, At: m.CreatedAt})
	}
	resp.Courier = a.live.forOrder(r.Context(), o, orders.StatusInTransit)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

// notifications — GET /api/orders/{id}/notifications: журнал уведомлений для диспетчера.
func (a *trackAPI) notifications(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "Заявка не найдена")
	if !ok {
		return
	}
	if _, err := a.orders.Get(r.Context(), id); err != nil {
		(&ordersAPI{}).storeFailed(w, "get order", err)
		return
	}
	list, err := notify.List(r.Context(), a.pool, id, "")
	if err != nil {
		slog.Error("list notifications", "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}
