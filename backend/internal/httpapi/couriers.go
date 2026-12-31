package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/yerzat45/delivery/backend/internal/couriers"
)

type couriersAPI struct {
	store *couriers.Store
}

func (a *couriersAPI) list(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.List(r.Context(), r.URL.Query().Get("active") == "true")
	if err != nil {
		a.storeFailed(w, "list couriers", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

type courierRequest struct {
	FullName *string `json:"full_name"`
	Phone    *string `json:"phone"`
	Login    *string `json:"login"`
	IsActive *bool   `json:"is_active"`
}

// courierLoginRe повторяет couriers_login_check. Первая — буква, чтобы логин не путался с телефоном.
var courierLoginRe = regexp.MustCompile(`^[a-z][a-z0-9._-]{2,31}$`)

func (fe fieldErrors) courierLogin(field, v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		fe[field] = "Обязательное поле"
	} else if !courierLoginRe.MatchString(v) {
		fe[field] = "От 3 до 32 символов: латинские буквы, цифры, точка, дефис, подчёркивание; первая — буква"
	}
	return v
}

func (a *couriersAPI) create(w http.ResponseWriter, r *http.Request) {
	var req courierRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	fe := fieldErrors{}
	name := fe.text("full_name", deref(req.FullName), maxNameLen, true)
	phone := fe.phone("phone", deref(req.Phone))
	login := fe.courierLogin("login", deref(req.Login))
	if len(fe) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "Проверьте поля курьера", fe)
		return
	}
	c, err := a.store.Create(r.Context(), name, phone, login)
	if err != nil {
		a.storeFailed(w, "create courier", err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// update — PATCH /api/couriers/{id}: меняются только переданные поля.
func (a *couriersAPI) update(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "Курьер не найден")
	if !ok {
		return
	}
	var req courierRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	fe := fieldErrors{}
	u := couriers.Update{IsActive: req.IsActive}
	if req.FullName != nil {
		v := fe.text("full_name", *req.FullName, maxNameLen, true)
		u.FullName = &v
	}
	if req.Phone != nil {
		v := fe.phone("phone", *req.Phone)
		u.Phone = &v
	}
	if req.Login != nil {
		v := fe.courierLogin("login", *req.Login)
		u.Login = &v
	}
	if len(fe) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "Проверьте поля курьера", fe)
		return
	}
	c, err := a.store.Update(r.Context(), id, u)
	if err != nil {
		a.storeFailed(w, "update courier", err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (a *couriersAPI) storeFailed(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, couriers.ErrNotFound):
		writeError(w, http.StatusNotFound, "Курьер не найден", nil)
	case errors.Is(err, couriers.ErrPhoneTaken):
		writeError(w, http.StatusUnprocessableEntity, "Курьер с таким телефоном уже есть", map[string]string{"phone": "Телефон уже занят"})
	case errors.Is(err, couriers.ErrLoginTaken):
		writeError(w, http.StatusUnprocessableEntity, "Такой логин уже занят", map[string]string{"login": "Логин уже занят"})
	case errors.Is(err, couriers.ErrHasActiveOrder):
		writeError(w, http.StatusConflict, "У курьера есть незакрытые заявки — сначала переназначьте их", nil)
	default:
		slog.Error(op, "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
