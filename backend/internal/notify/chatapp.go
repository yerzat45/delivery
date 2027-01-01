package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Sender отправляет текст на номер телефона и возвращает id сообщения у провайдера.
type Sender interface {
	Send(ctx context.Context, phone, text, tracking string) (string, error)
}

// ErrNotConfigured — канал не настроен; уведомление помечается skipped.
var ErrNotConfigured = errors.New("sender is not configured")

// ChatAppDefaultURL — адрес API ChatApp.
const ChatAppDefaultURL = "https://api.chatapp.online"

// ChatApp — клиент API ChatApp (https://api.chatapp.online/docs/) для отправки сообщений в WhatsApp.
// Токен доступа (живёт 24 часа) получается по email, паролю и appId, обновляется по refresh-токену.
type ChatApp struct {
	BaseURL   string
	Email     string
	Password  string
	AppID     string
	LicenseID string
	// Messenger — тип мессенджера в ChatApp: grWhatsApp, caWhatsApp или WhatsApp,
	// смотря как подключён номер в кабинете ChatApp.
	Messenger string
	HTTP      *http.Client

	mu           sync.Mutex
	access       string
	accessUntil  time.Time
	refresh      string
	refreshUntil time.Time
}

// Configured — заданы ли все обязательные настройки.
func (c *ChatApp) Configured() bool {
	return c != nil && c.Email != "" && c.Password != "" && c.AppID != "" && c.LicenseID != ""
}

type chatAppResponse struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// apiError — ошибка ответа ChatApp.
type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("chatapp: HTTP %d %s %s", e.Status, e.Code, e.Message)
}

func (e *apiError) unauthorized() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden ||
		strings.Contains(e.Code, "Token")
}

func (c *ChatApp) do(ctx context.Context, method, path string, headers map[string]string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	base := c.BaseURL
	if base == "" {
		base = ChatAppDefaultURL
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Lang", "ru")
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("chatapp: %w", err)
	}
	defer resp.Body.Close()

	var r chatAppResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return &apiError{Status: resp.StatusCode, Message: "invalid response: " + err.Error()}
	}
	if resp.StatusCode >= 300 || !r.Success {
		e := &apiError{Status: resp.StatusCode}
		if r.Error != nil {
			e.Code, e.Message = r.Error.Code, r.Error.Message
		}
		return e
	}
	if out != nil {
		return json.Unmarshal(r.Data, out)
	}
	return nil
}

type tokens struct {
	AccessToken         string `json:"accessToken"`
	AccessTokenEndTime  int64  `json:"accessTokenEndTime"`
	RefreshToken        string `json:"refreshToken"`
	RefreshTokenEndTime int64  `json:"refreshTokenEndTime"`
}

// token возвращает действующий токен доступа: из памяти, по refresh-токену или по паролю.
func (c *ChatApp) token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	// Запас в минуту, чтобы токен не истёк по дороге.
	if c.access != "" && now.Add(time.Minute).Before(c.accessUntil) {
		return c.access, nil
	}
	var t tokens
	err := errors.New("no refresh token")
	if c.refresh != "" && now.Add(time.Minute).Before(c.refreshUntil) {
		err = c.do(ctx, http.MethodPost, "/v1/tokens/refresh", map[string]string{"Refresh": c.refresh}, nil, &t)
	}
	// Refresh-токена нет, он истёк или ChatApp его отверг — входим заново по паролю.
	if err != nil {
		t = tokens{}
		err = c.do(ctx, http.MethodPost, "/v1/tokens", nil,
			map[string]string{"email": c.Email, "password": c.Password, "appId": c.AppID}, &t)
	}
	if err != nil {
		return "", err
	}
	if t.AccessToken == "" {
		return "", errors.New("chatapp: empty access token")
	}
	c.access, c.refresh = t.AccessToken, t.RefreshToken
	c.accessUntil = unixOr(t.AccessTokenEndTime, now.Add(23*time.Hour))
	c.refreshUntil = unixOr(t.RefreshTokenEndTime, now.Add(13*24*time.Hour))
	return c.access, nil
}

func unixOr(sec int64, fallback time.Time) time.Time {
	if sec <= 0 {
		return fallback
	}
	return time.Unix(sec, 0)
}

func (c *ChatApp) dropAccess() {
	c.mu.Lock()
	c.access = ""
	c.mu.Unlock()
}

// Send отправляет текст в WhatsApp на номер phone (+77001234567 или цифры).
func (c *ChatApp) Send(ctx context.Context, phone, text, tracking string) (string, error) {
	if !c.Configured() {
		return "", ErrNotConfigured
	}
	chatID := strings.TrimPrefix(phone, "+")
	messenger := c.Messenger
	if messenger == "" {
		messenger = "grWhatsApp"
	}
	path := fmt.Sprintf("/v1/licenses/%s/messengers/%s/chats/%s/messages/text",
		url.PathEscape(c.LicenseID), url.PathEscape(messenger), url.PathEscape(chatID))
	body := map[string]any{"text": text, "sender": "system"}
	if tracking != "" {
		body["tracking"] = tracking
	}

	// id сообщения читаем как есть (строка или число): ошибка разбора после успешной отправки
	// привела бы к повторной отправке того же сообщения.
	var out struct {
		ID json.RawMessage `json:"id"`
	}
	for attempt := 0; ; attempt++ {
		tok, err := c.token(ctx)
		if err != nil {
			return "", err
		}
		err = c.do(ctx, http.MethodPost, path, map[string]string{"Authorization": tok}, body, &out)
		var ae *apiError
		if errors.As(err, &ae) && ae.unauthorized() && attempt == 0 {
			c.dropAccess() // токен отозван раньше срока — получим новый и повторим один раз
			continue
		}
		return strings.Trim(string(out.ID), `"`), err
	}
}

// Licenses возвращает список лицензий аккаунта (GET /v1/licenses) как есть — для проверки
// настроек: там видны licenseId и типы подключённых мессенджеров.
func (c *ChatApp) Licenses(ctx context.Context) (json.RawMessage, error) {
	if c == nil || c.Email == "" || c.Password == "" || c.AppID == "" {
		return nil, ErrNotConfigured
	}
	tok, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	var out json.RawMessage
	err = c.do(ctx, http.MethodGet, "/v1/licenses", map[string]string{"Authorization": tok}, nil, &out)
	return out, err
}
