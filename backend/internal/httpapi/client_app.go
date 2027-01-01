package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/yerzat45/delivery/backend/internal/auth"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// clientAppAPI — раздел клиента: /api/client/...
// Клиент берётся из токена (роль client) и видит только заказы, которые оформил сам.
type clientAppAPI struct {
	ordersAPI *ordersAPI
	live      *liveAPI
}

func clientID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	u, ok := auth.FromContext(r.Context())
	if !ok || u.Role != auth.RoleClient {
		authError(w, http.StatusForbidden)
		return 0, false
	}
	return u.ID, true
}

// forClient заменяет допустимые переходы на те, что доступны клиенту.
func forClient(o orders.Order) orders.Order {
	o.NextStatuses = orders.ClientNextStatuses(o.Status)
	return o
}

// list — GET /api/client/orders: заказы клиента, новые первыми.
func (a *clientAppAPI) list(w http.ResponseWriter, r *http.Request) {
	id, ok := clientID(w, r)
	if !ok {
		return
	}
	list, err := a.ordersAPI.store.List(r.Context(), orders.ListFilter{ClientID: id, Limit: 200})
	if err != nil {
		a.ordersAPI.storeFailed(w, "client orders", err)
		return
	}
	for i := range list {
		list[i] = forClient(list[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// create — POST /api/client/orders: клиент оформляет заказ (адреса проверяются в 2GIS).
func (a *clientAppAPI) create(w http.ResponseWriter, r *http.Request) {
	id, ok := clientID(w, r)
	if !ok {
		return
	}
	var req orderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	f, ok := a.ordersAPI.prepareFields(w, r, req, nil)
	if !ok {
		return
	}
	f.ClientID = &id
	o, err := a.ordersAPI.store.Create(r.Context(), f)
	if err != nil {
		slog.Error("client create order", "err", err)
		writeError(w, http.StatusInternalServerError, "Не удалось сохранить заказ", nil)
		return
	}
	writeJSON(w, http.StatusCreated, forClient(o))
}

// own — заказ клиента из пути; чужой заказ для клиента не существует.
func (a *clientAppAPI) own(w http.ResponseWriter, r *http.Request) (orders.Order, bool) {
	client, ok := clientID(w, r)
	if !ok {
		return orders.Order{}, false
	}
	id, ok := idParam(w, r, "Заказ не найден")
	if !ok {
		return orders.Order{}, false
	}
	o, err := a.ordersAPI.store.Get(r.Context(), id)
	if err == nil && (o.ClientID == nil || *o.ClientID != client) {
		err = orders.ErrNotFound
	}
	if err != nil {
		a.ordersAPI.storeFailed(w, "client get order", err)
		return orders.Order{}, false
	}
	return o, true
}

// history — GET /api/client/orders/{id}/history.
func (a *clientAppAPI) history(w http.ResponseWriter, r *http.Request) {
	o, ok := a.own(w, r)
	if !ok {
		return
	}
	h, err := a.ordersAPI.store.History(r.Context(), o.ID)
	if err != nil {
		a.ordersAPI.storeFailed(w, "client order history", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": h})
}

// changeStatus — POST /api/client/orders/{id}/status {"status":"cancelled"}:
// клиент может только отменить заказ, пока его не взял курьер.
func (a *clientAppAPI) changeStatus(w http.ResponseWriter, r *http.Request) {
	client, ok := clientID(w, r)
	if !ok {
		return
	}
	id, ok := idParam(w, r, "Заказ не найден")
	if !ok {
		return
	}
	var req statusRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !orders.ValidStatus(req.Status) {
		writeError(w, http.StatusUnprocessableEntity, "Неизвестный статус", map[string]string{"status": "Неизвестный статус"})
		return
	}
	o, err := a.ordersAPI.store.ChangeStatus(r.Context(), id, orders.StatusChange{
		Status: req.Status, Comment: "Отменён клиентом", AsClient: &client,
	})
	if err != nil {
		if errors.Is(err, orders.ErrInvalidTransition) {
			writeError(w, http.StatusConflict, "Заказ уже взят курьером, отменить его можно через диспетчера", nil)
			return
		}
		a.ordersAPI.storeFailed(w, "client change status", err)
		return
	}
	writeJSON(w, http.StatusOK, forClient(o))
}
