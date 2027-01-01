package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/yerzat45/delivery/backend/internal/auth"
	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// courierAppAPI — API мобильной части курьера: /api/courier/...
// Курьер берётся из токена (роль courier), чужие заявки ему не видны.
type courierAppAPI struct {
	orders    *orders.Store
	couriers  *couriers.Store
	ordersAPI *ordersAPI
}

// courier — курьер вошедшего пользователя; при ошибке отвечает сам.
func (a *courierAppAPI) courier(w http.ResponseWriter, r *http.Request) (couriers.Courier, bool) {
	u, ok := auth.FromContext(r.Context())
	if !ok || u.CourierID == nil {
		authError(w, http.StatusForbidden)
		return couriers.Courier{}, false
	}
	c, err := a.couriers.Get(r.Context(), *u.CourierID)
	if err != nil {
		(&couriersAPI{}).storeFailed(w, "get courier", err)
		return couriers.Courier{}, false
	}
	return c, true
}

// forCourier заменяет допустимые переходы на те, что доступны курьеру.
func forCourier(o orders.Order) orders.Order {
	o.NextStatuses = orders.CourierNextStatuses(o.Status)
	return o
}

func (a *courierAppAPI) me(w http.ResponseWriter, r *http.Request) {
	if c, ok := a.courier(w, r); ok {
		writeJSON(w, http.StatusOK, c)
	}
}

// list — GET /api/courier/orders: незакрытые заявки курьера,
// с ?closed=true — последние 30 закрытых.
func (a *courierAppAPI) list(w http.ResponseWriter, r *http.Request) {
	c, ok := a.courier(w, r)
	if !ok {
		return
	}
	f := orders.ListFilter{CourierID: c.ID, Active: true, Limit: 200}
	if r.URL.Query().Get("closed") == "true" {
		f = orders.ListFilter{CourierID: c.ID, Closed: true, Limit: 30}
	}
	list, err := a.orders.List(r.Context(), f)
	if err != nil {
		a.ordersAPI.storeFailed(w, "courier orders", err)
		return
	}
	for i := range list {
		list[i] = forCourier(list[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// changeStatus — POST /api/courier/orders/{id}/status: {"status", "comment"}.
func (a *courierAppAPI) changeStatus(w http.ResponseWriter, r *http.Request) {
	c, ok := a.courier(w, r)
	if !ok {
		return
	}
	id, ok := idParam(w, r, "Заявка не найдена")
	if !ok {
		return
	}
	var req statusRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Comment = strings.TrimSpace(req.Comment)
	if utf8.RuneCountInString(req.Comment) > maxCommentLen {
		writeError(w, http.StatusUnprocessableEntity, "Слишком длинный комментарий", map[string]string{"comment": "Слишком длинное значение"})
		return
	}
	if !orders.ValidStatus(req.Status) {
		writeError(w, http.StatusUnprocessableEntity, "Неизвестный статус", map[string]string{"status": "Неизвестный статус"})
		return
	}

	o, err := a.orders.ChangeStatus(r.Context(), id, orders.StatusChange{
		Status: req.Status, Comment: req.Comment, AsCourier: &c.ID,
	})
	if errors.Is(err, orders.ErrReasonRequired) {
		writeError(w, http.StatusUnprocessableEntity, "Укажите причину", map[string]string{"comment": "Укажите причину"})
		return
	}
	if err != nil {
		a.ordersAPI.storeFailed(w, "courier change status", err)
		return
	}
	if orders.IsFinal(o.Status) {
		// Доставок больше нет — геопозиция курьера больше никому не нужна.
		if err := a.couriers.ForgetLocationIfIdle(r.Context(), c.ID); err != nil {
			slog.Error("forget courier location", "err", err)
		}
	}
	writeJSON(w, http.StatusOK, forCourier(o))
}

// available — GET /api/courier/orders/available: свободные заказы (созданные и без курьера),
// старые первыми. Телефоны отправителя и получателя курьер видит, только когда возьмёт заказ.
func (a *courierAppAPI) available(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.courier(w, r); !ok {
		return
	}
	list, err := a.orders.List(r.Context(), orders.ListFilter{Available: true, Limit: 100})
	if err != nil {
		a.ordersAPI.storeFailed(w, "available orders", err)
		return
	}
	for i := range list {
		list[i] = forCourier(list[i])
		list[i].SenderPhone, list[i].RecipientPhone = "", ""
		list[i].ClientID, list[i].ClientName = nil, nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// take — POST /api/courier/orders/{id}/take: курьер берёт свободный заказ себе.
// Если заказ уже взял кто-то другой — 409.
func (a *courierAppAPI) take(w http.ResponseWriter, r *http.Request) {
	c, ok := a.courier(w, r)
	if !ok {
		return
	}
	id, ok := idParam(w, r, "Заказ не найден")
	if !ok {
		return
	}
	o, err := a.orders.ChangeStatus(r.Context(), id, orders.StatusChange{
		Status: orders.StatusAssigned, AsCourier: &c.ID, Comment: "Курьер взял заказ",
	})
	switch {
	case errors.Is(err, orders.ErrAlreadyTaken):
		writeError(w, http.StatusConflict, "Заказ уже взял другой курьер", nil)
	case errors.Is(err, orders.ErrFinal):
		writeError(w, http.StatusConflict, "Заказ отменён", nil)
	case err != nil:
		a.ordersAPI.storeFailed(w, "courier take order", err)
	default:
		writeJSON(w, http.StatusOK, forCourier(o))
	}
}
