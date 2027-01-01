package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// errorResponse — единый формат ошибки API. Fields — ошибки по полям формы.
type errorResponse struct {
	Error  string            `json:"error"`
	Fields map[string]string `json:"fields,omitempty"`
}

func writeError(w http.ResponseWriter, code int, msg string, fields map[string]string) {
	writeJSON(w, code, errorResponse{Error: msg, Fields: fields})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректный JSON", nil)
		return false
	}
	return true
}

// idParam читает {id} из пути; при ошибке отвечает 404 с текстом notFound.
func idParam(w http.ResponseWriter, r *http.Request, notFound string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, notFound, nil)
		return 0, false
	}
	return id, true
}

type ordersAPI struct {
	store    *orders.Store
	geocoder geocode.Geocoder
}

// orderRequest — тело создания и редактирования заявки.
type orderRequest struct {
	SenderName      string `json:"sender_name"`
	SenderPhone     string `json:"sender_phone"`
	PickupAddress   string `json:"pickup_address"`
	RecipientName   string `json:"recipient_name"`
	RecipientPhone  string `json:"recipient_phone"`
	DeliveryAddress string `json:"delivery_address"`
	Comment         string `json:"comment"`
}

func (a *ordersAPI) create(w http.ResponseWriter, r *http.Request) {
	var req orderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	f, ok := a.prepareFields(w, r, req, nil)
	if !ok {
		return
	}
	o, err := a.store.Create(r.Context(), f)
	if err != nil {
		slog.Error("create order", "err", err)
		writeError(w, http.StatusInternalServerError, "Не удалось сохранить заявку", nil)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

// update — PUT /api/orders/{id}: все поля заявки целиком.
func (a *ordersAPI) update(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "Заявка не найдена")
	if !ok {
		return
	}
	var req orderRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := a.store.Get(r.Context(), id)
	if err != nil {
		a.storeFailed(w, "get order", err)
		return
	}
	if orders.IsFinal(current.Status) {
		a.storeFailed(w, "update order", orders.ErrFinal)
		return
	}
	f, ok := a.prepareFields(w, r, req, &current)
	if !ok {
		return
	}
	o, err := a.store.Update(r.Context(), id, f)
	if err != nil {
		a.storeFailed(w, "update order", err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// prepareFields проверяет поля и находит координаты адресов в 2GIS.
// Для редактирования (current != nil) неизменённый адрес повторно не геокодируется.
// При ошибке сам отвечает клиенту и возвращает false.
func (a *ordersAPI) prepareFields(w http.ResponseWriter, r *http.Request, req orderRequest, current *orders.Order) (orders.Fields, bool) {
	f, fields := validateFields(req)
	if len(fields) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "Проверьте поля заявки", fields)
		return f, false
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	addresses := []struct {
		field    string
		address  string
		lat, lon *float64
		old      string
		oldLat   *float64
		oldLon   *float64
	}{
		{field: "pickup_address", address: f.PickupAddress, lat: &f.PickupLat, lon: &f.PickupLon},
		{field: "delivery_address", address: f.DeliveryAddress, lat: &f.DeliveryLat, lon: &f.DeliveryLon},
	}
	if current != nil {
		addresses[0].old, addresses[0].oldLat, addresses[0].oldLon = current.PickupAddress, current.PickupLat, current.PickupLon
		addresses[1].old, addresses[1].oldLat, addresses[1].oldLon = current.DeliveryAddress, current.DeliveryLat, current.DeliveryLon
	}

	for _, ad := range addresses {
		if current != nil && ad.address == ad.old && ad.oldLat != nil && ad.oldLon != nil {
			*ad.lat, *ad.lon = *ad.oldLat, *ad.oldLon
			continue
		}
		res, err := a.geocoder.Geocode(ctx, ad.address)
		switch {
		case errors.Is(err, geocode.ErrNotFound):
			fields[ad.field] = "Адрес не найден в 2GIS"
			continue
		case err != nil:
			geocodeFailed(w, err)
			return f, false
		}
		*ad.lat, *ad.lon = res[0].Lat, res[0].Lon
	}
	if len(fields) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "Проверьте поля заявки", fields)
		return f, false
	}
	return f, true
}

func (a *ordersAPI) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := orders.ListFilter{Status: q.Get("status"), Active: q.Get("active") == "true", Limit: 100}
	if f.Status != "" && !orders.ValidStatus(f.Status) {
		writeError(w, http.StatusBadRequest, "Неизвестный статус", nil)
		return
	}
	if v := q.Get("courier_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "Некорректный courier_id", nil)
			return
		}
		f.CourierID = id
	}
	if v := q.Get("client_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "Некорректный client_id", nil)
			return
		}
		f.ClientID = id
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeError(w, http.StatusBadRequest, "limit должен быть от 1 до 500", nil)
			return
		}
		f.Limit = n
	}

	list, err := a.store.List(r.Context(), f)
	if err != nil {
		a.storeFailed(w, "list orders", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *ordersAPI) get(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "Заявка не найдена")
	if !ok {
		return
	}
	o, err := a.store.Get(r.Context(), id)
	if err != nil {
		a.storeFailed(w, "get order", err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (a *ordersAPI) history(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "Заявка не найдена")
	if !ok {
		return
	}
	h, err := a.store.History(r.Context(), id)
	if err != nil {
		a.storeFailed(w, "order history", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": h})
}

type statusRequest struct {
	Status    string `json:"status"`
	CourierID *int64 `json:"courier_id"`
	Comment   string `json:"comment"`
}

// changeStatus — POST /api/orders/{id}/status.
// {"status":"assigned","courier_id":N} назначает (или переназначает) курьера.
func (a *ordersAPI) changeStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "Заявка не найдена")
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
	req.Comment = strings.TrimSpace(req.Comment)
	if utf8.RuneCountInString(req.Comment) > maxCommentLen {
		writeError(w, http.StatusUnprocessableEntity, "Слишком длинный комментарий", map[string]string{"comment": "Слишком длинное значение"})
		return
	}

	o, err := a.store.ChangeStatus(r.Context(), id, orders.StatusChange{
		Status: req.Status, CourierID: req.CourierID, Comment: req.Comment,
	})
	if err != nil {
		a.storeFailed(w, "change status", err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// storeFailed переводит ошибки хранилища в ответы API.
func (a *ordersAPI) storeFailed(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, orders.ErrNotFound):
		writeError(w, http.StatusNotFound, "Заявка не найдена", nil)
	case errors.Is(err, orders.ErrFinal):
		writeError(w, http.StatusConflict, "Заявка закрыта, изменить её нельзя", nil)
	case errors.Is(err, orders.ErrInvalidTransition):
		writeError(w, http.StatusConflict, "Из текущего статуса нельзя перейти в выбранный", nil)
	case errors.Is(err, orders.ErrCourierRequired):
		writeError(w, http.StatusUnprocessableEntity, "Выберите курьера", map[string]string{"courier_id": "Выберите курьера"})
	case errors.Is(err, orders.ErrCourierNotFound):
		writeError(w, http.StatusUnprocessableEntity, "Курьер не найден", map[string]string{"courier_id": "Курьер не найден"})
	case errors.Is(err, orders.ErrCourierInactive):
		writeError(w, http.StatusUnprocessableEntity, "Курьер отключён", map[string]string{"courier_id": "Курьер отключён"})
	default:
		slog.Error(op, "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
	}
}

// geocodeHandler — проверка адреса из формы: GET /api/geocode?q=...
func (a *ordersAPI) geocodeHandler(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "Укажите адрес", nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	res, err := a.geocoder.Geocode(ctx, q)
	switch {
	case errors.Is(err, geocode.ErrNotFound):
		writeError(w, http.StatusNotFound, "Адрес не найден в 2GIS", nil)
	case err != nil:
		geocodeFailed(w, err)
	default:
		if len(res) > 5 {
			res = res[:5]
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": res})
	}
}

func geocodeFailed(w http.ResponseWriter, err error) {
	if errors.Is(err, geocode.ErrNotConfigured) {
		writeError(w, http.StatusServiceUnavailable, "Геокодер 2GIS не настроен: задайте DGIS_API_KEY", nil)
		return
	}
	slog.Error("geocode", "err", err)
	writeError(w, http.StatusBadGateway, "Геокодер 2GIS недоступен, попробуйте позже", nil)
}

const (
	maxNameLen    = 200
	maxAddressLen = 500
	maxCommentLen = 2000
)

type fieldErrors map[string]string

func (fe fieldErrors) text(field, v string, max int, required bool) string {
	v = strings.TrimSpace(v)
	switch {
	case required && v == "":
		fe[field] = "Обязательное поле"
	case utf8.RuneCountInString(v) > max:
		fe[field] = "Слишком длинное значение"
	}
	return v
}

func (fe fieldErrors) phone(field, v string) string {
	p, ok := normalizePhone(v)
	if !ok {
		if strings.TrimSpace(v) == "" {
			fe[field] = "Обязательное поле"
		} else {
			fe[field] = "Телефон в формате +7 700 123 45 67"
		}
	}
	return p
}

// validateFields проверяет поля заявки и приводит телефоны к виду +XXXXXXXXXXX.
func validateFields(req orderRequest) (orders.Fields, map[string]string) {
	fe := fieldErrors{}
	f := orders.Fields{
		SenderName:      fe.text("sender_name", req.SenderName, maxNameLen, true),
		SenderPhone:     fe.phone("sender_phone", req.SenderPhone),
		PickupAddress:   fe.text("pickup_address", req.PickupAddress, maxAddressLen, true),
		RecipientName:   fe.text("recipient_name", req.RecipientName, maxNameLen, true),
		RecipientPhone:  fe.phone("recipient_phone", req.RecipientPhone),
		DeliveryAddress: fe.text("delivery_address", req.DeliveryAddress, maxAddressLen, true),
		Comment:         fe.text("comment", req.Comment, maxCommentLen, false),
	}
	return f, fe
}

// normalizePhone оставляет только цифры и возвращает "+цифры".
// Номер из 11 цифр, начинающийся с 8, считается местным форматом и переводится в +7.
func normalizePhone(s string) (string, bool) {
	var digits []byte
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits = append(digits, byte(r))
		case r == '+' || r == ' ' || r == '-' || r == '(' || r == ')':
		default:
			return "", false
		}
	}
	if len(digits) == 11 && digits[0] == '8' {
		digits[0] = '7'
	}
	if len(digits) < 10 || len(digits) > 15 {
		return "", false
	}
	return "+" + string(digits), true
}
