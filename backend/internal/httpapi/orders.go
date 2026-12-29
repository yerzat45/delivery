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

type ordersAPI struct {
	store    *orders.Store
	geocoder geocode.Geocoder
}

type createOrderRequest struct {
	SenderName      string `json:"sender_name"`
	SenderPhone     string `json:"sender_phone"`
	PickupAddress   string `json:"pickup_address"`
	RecipientName   string `json:"recipient_name"`
	RecipientPhone  string `json:"recipient_phone"`
	DeliveryAddress string `json:"delivery_address"`
	Comment         string `json:"comment"`
}

func (a *ordersAPI) create(w http.ResponseWriter, r *http.Request) {
	var req createOrderRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректный JSON", nil)
		return
	}

	n, fields := validateCreate(req)
	if len(fields) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "Проверьте поля заявки", fields)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Оба адреса проверяются геокодером 2GIS; координаты берутся из первого результата.
	addresses := []struct {
		field    string
		address  string
		lat, lon *float64
	}{
		{"pickup_address", n.PickupAddress, &n.PickupLat, &n.PickupLon},
		{"delivery_address", n.DeliveryAddress, &n.DeliveryLat, &n.DeliveryLon},
	}
	for _, ad := range addresses {
		res, err := a.geocoder.Geocode(ctx, ad.address)
		switch {
		case errors.Is(err, geocode.ErrNotFound):
			fields[ad.field] = "Адрес не найден в 2GIS"
			continue
		case err != nil:
			a.geocodeFailed(w, err)
			return
		}
		*ad.lat, *ad.lon = res[0].Lat, res[0].Lon
	}
	if len(fields) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "Проверьте поля заявки", fields)
		return
	}

	o, err := a.store.Create(ctx, n)
	if err != nil {
		slog.Error("create order", "err", err)
		writeError(w, http.StatusInternalServerError, "Не удалось сохранить заявку", nil)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

func (a *ordersAPI) list(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "" && !orders.ValidStatus(status) {
		writeError(w, http.StatusBadRequest, "Неизвестный статус", nil)
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeError(w, http.StatusBadRequest, "limit должен быть от 1 до 500", nil)
			return
		}
		limit = n
	}

	list, err := a.store.List(r.Context(), status, limit)
	if err != nil {
		slog.Error("list orders", "err", err)
		writeError(w, http.StatusInternalServerError, "Не удалось загрузить заявки", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *ordersAPI) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Заявка не найдена", nil)
		return
	}
	o, err := a.store.Get(r.Context(), id)
	switch {
	case errors.Is(err, orders.ErrNotFound):
		writeError(w, http.StatusNotFound, "Заявка не найдена", nil)
	case err != nil:
		slog.Error("get order", "err", err)
		writeError(w, http.StatusInternalServerError, "Не удалось загрузить заявку", nil)
	default:
		writeJSON(w, http.StatusOK, o)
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
		a.geocodeFailed(w, err)
	default:
		if len(res) > 5 {
			res = res[:5]
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": res})
	}
}

func (a *ordersAPI) geocodeFailed(w http.ResponseWriter, err error) {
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

// validateCreate проверяет поля заявки и приводит телефоны к виду +XXXXXXXXXXX.
func validateCreate(req createOrderRequest) (orders.NewOrder, map[string]string) {
	fields := map[string]string{}
	text := func(field, v string, max int, required bool) string {
		v = strings.TrimSpace(v)
		switch {
		case required && v == "":
			fields[field] = "Обязательное поле"
		case utf8.RuneCountInString(v) > max:
			fields[field] = "Слишком длинное значение"
		}
		return v
	}
	phone := func(field, v string) string {
		p, ok := normalizePhone(v)
		if !ok {
			if strings.TrimSpace(v) == "" {
				fields[field] = "Обязательное поле"
			} else {
				fields[field] = "Телефон в формате +7 700 123 45 67"
			}
		}
		return p
	}

	n := orders.NewOrder{
		SenderName:      text("sender_name", req.SenderName, maxNameLen, true),
		SenderPhone:     phone("sender_phone", req.SenderPhone),
		PickupAddress:   text("pickup_address", req.PickupAddress, maxAddressLen, true),
		RecipientName:   text("recipient_name", req.RecipientName, maxNameLen, true),
		RecipientPhone:  phone("recipient_phone", req.RecipientPhone),
		DeliveryAddress: text("delivery_address", req.DeliveryAddress, maxAddressLen, true),
		Comment:         text("comment", req.Comment, maxCommentLen, false),
	}
	return n, fields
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
