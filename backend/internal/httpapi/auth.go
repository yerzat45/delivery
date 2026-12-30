package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yerzat45/delivery/backend/internal/auth"
)

type authAPI struct {
	auth *auth.Service
	// byLogin — неудачи по паре IP+логин, byIP — по IP в целом (перебор многих логинов).
	byLogin *auth.Limiter
	byIP    *auth.Limiter
	// registrations — регистрации клиентов с одного IP (защита от массовой регистрации
	// и перебора занятых телефонов).
	registrations *auth.Limiter
}

func newAuthAPI(s *auth.Service) *authAPI {
	return &authAPI{
		auth:    s,
		byLogin: auth.NewLimiter(5, 15*time.Minute),
		byIP:    auth.NewLimiter(30, 15*time.Minute),

		registrations: auth.NewLimiter(10, time.Hour),
	}
}

// authError — ответ middleware при отказе в доступе.
func authError(w http.ResponseWriter, code int) {
	switch code {
	case http.StatusUnauthorized:
		w.Header().Set("WWW-Authenticate", `Bearer realm="tms"`)
		writeError(w, code, "Нужно войти", nil)
	case http.StatusForbidden:
		writeError(w, code, "Недостаточно прав", nil)
	default:
		writeError(w, code, "Внутренняя ошибка, попробуйте позже", nil)
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type loginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      auth.User `json:"user"`
}

// login — POST /api/auth/login.
func (a *authAPI) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Login) == "" || req.Password == "" {
		writeError(w, http.StatusUnprocessableEntity, "Введите логин и пароль", nil)
		return
	}
	ip := clientIP(r)
	loginKey := ip + "|" + auth.NormalizeLogin(req.Login)
	for _, check := range []struct {
		l   *auth.Limiter
		key string
	}{{a.byLogin, loginKey}, {a.byIP, ip}} {
		if ok, wait := check.l.Allowed(check.key); !ok {
			w.Header().Set("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
			writeError(w, http.StatusTooManyRequests,
				fmt.Sprintf("Слишком много попыток входа. Попробуйте через %d мин.", int(math.Ceil(wait.Minutes()))), nil)
			return
		}
	}

	u, token, exp, err := a.auth.Login(r.Context(), req.Login, req.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		a.byLogin.Fail(loginKey)
		a.byIP.Fail(ip)
		writeError(w, http.StatusUnauthorized, "Неверный логин или пароль", nil)
		return
	}
	if err != nil {
		slog.Error("login", "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
		return
	}
	a.byLogin.Reset(loginKey)
	slog.Info("login", "user", u.String(), "ip", ip)
	writeJSON(w, http.StatusOK, loginResponse{Token: token, ExpiresAt: exp, User: u})
}

type registerRequest struct {
	FullName string `json:"full_name"`
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

// register — POST /api/auth/register: клиент регистрируется сам (телефон и пароль, без SMS)
// и сразу получает токен.
func (a *authAPI) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	fe := fieldErrors{}
	name := fe.text("full_name", req.FullName, maxNameLen, true)
	phone := fe.phone("phone", req.Phone)
	if utf8.RuneCountInString(req.Password) < auth.MinPasswordLen {
		fe["password"] = fmt.Sprintf("Не короче %d символов", auth.MinPasswordLen)
	} else if len(req.Password) > 72 { // предел bcrypt
		fe["password"] = "Слишком длинный пароль"
	}
	if len(fe) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "Проверьте поля", fe)
		return
	}
	ip := clientIP(r)
	if ok, wait := a.registrations.Allowed(ip); !ok {
		w.Header().Set("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
		writeError(w, http.StatusTooManyRequests,
			fmt.Sprintf("Слишком много регистраций. Попробуйте через %d мин.", int(math.Ceil(wait.Minutes()))), nil)
		return
	}
	a.registrations.Fail(ip)

	u, err := a.auth.RegisterClient(r.Context(), phone, req.Password, name)
	switch {
	case errors.Is(err, auth.ErrLoginTaken):
		msg := "Этот телефон уже зарегистрирован. Войдите с паролем."
		writeError(w, http.StatusConflict, msg, map[string]string{"phone": msg})
		return
	case errors.Is(err, auth.ErrWeakPassword), errors.Is(err, auth.ErrInvalidPhone):
		writeError(w, http.StatusUnprocessableEntity, "Проверьте поля", nil)
		return
	case err != nil:
		slog.Error("register client", "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
		return
	}
	token, exp, err := a.auth.Issue(u)
	if err != nil {
		slog.Error("issue token", "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
		return
	}
	slog.Info("register client", "user", u.String(), "ip", ip)
	writeJSON(w, http.StatusCreated, loginResponse{Token: token, ExpiresAt: exp, User: u})
}

// me — GET /api/auth/me: текущий пользователь.
func (a *authAPI) me(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.FromContext(r.Context())
	writeJSON(w, http.StatusOK, u)
}

// setCourierPassword — PUT /api/couriers/{id}/password {"password"}: диспетчер выдаёт курьеру вход.
func (a *authAPI) setCourierPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "Курьер не найден")
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	err := a.auth.SetCourierPassword(r.Context(), id, req.Password)
	switch {
	case errors.Is(err, auth.ErrWeakPassword):
		msg := fmt.Sprintf("Не короче %d символов", auth.MinPasswordLen)
		writeError(w, http.StatusUnprocessableEntity, msg, map[string]string{"password": msg})
	case errors.Is(err, auth.ErrCourierNotFound):
		writeError(w, http.StatusNotFound, "Курьер не найден", nil)
	case errors.Is(err, auth.ErrLoginTaken):
		writeError(w, http.StatusConflict, "Телефон курьера уже занят другой учётной записью", nil)
	case err != nil:
		slog.Error("set courier password", "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
