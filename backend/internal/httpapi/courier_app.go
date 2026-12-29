package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// courierAppAPI — API мобильной части курьера: /api/courier/{courierId}/...
// До этапа 6 курьер определяется по id в пути; потом его заменит курьер из JWT.
type courierAppAPI struct {
	orders    *orders.Store
	couriers  *couriers.Store
	ordersAPI *ordersAPI
}

// courier находит курьера из пути; при ошибке отвечает сам.
func (a *courierAppAPI) courier(w http.ResponseWriter, r *http.Request) (couriers.Courier, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "courierId"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "Курьер не найден", nil)
		return couriers.Courier{}, false
	}
	c, err := a.couriers.Get(r.Context(), id)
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

// list — GET /api/courier/{courierId}/orders: незакрытые заявки курьера,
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

// changeStatus — POST /api/courier/{courierId}/orders/{id}/status: {"status", "comment"}.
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
	writeJSON(w, http.StatusOK, forCourier(o))
}
