package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yerzat45/delivery/backend/internal/orders"
)

func TestChatAppSend(t *testing.T) {
	var logins, sends, refreshes atomic.Int32
	var revoke atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/tokens":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["email"] != "e@x" || body["password"] != "pw" || body["appId"] != "app" {
				w.WriteHeader(403)
				_, _ = w.Write([]byte(`{"success":false,"error":{"code":"ApiAuthError","message":"bad"}}`))
				return
			}
			n := logins.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
				"accessToken": "tok" + string(rune('0'+n)), "accessTokenEndTime": time.Now().Add(24 * time.Hour).Unix(),
				"refreshToken": "ref", "refreshTokenEndTime": time.Now().Add(14 * 24 * time.Hour).Unix(),
			}})
		case r.Method == "POST" && r.URL.Path == "/v1/tokens/refresh":
			if r.Header.Get("Refresh") != "ref" {
				w.WriteHeader(403)
				_, _ = w.Write([]byte(`{"success":false,"error":{"code":"ApiInvalidTokenError","message":"Invalid Token"}}`))
				return
			}
			refreshes.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
				"accessToken": "tokR", "accessTokenEndTime": time.Now().Add(24 * time.Hour).Unix(),
				"refreshToken": "ref", "refreshTokenEndTime": time.Now().Add(14 * 24 * time.Hour).Unix(),
			}})
		case r.Method == "POST" && r.URL.Path == "/v1/licenses/42/messengers/grWhatsApp/chats/77014445566/messages/text":
			tok := r.Header.Get("Authorization")
			if revoke.Load() && tok == "tok1" {
				w.WriteHeader(403)
				_, _ = w.Write([]byte(`{"success":false,"error":{"code":"ApiInvalidTokenError","message":"Invalid Token"}}`))
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if !strings.HasPrefix(tok, "tok") || body["text"] != "привет" || body["tracking"] != "t-1" {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"success":false,"error":{"code":"Bad","message":"bad request"}}`))
				return
			}
			sends.Add(1)
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":12345,"chatId":"77014445566"}}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"success":false,"error":{"code":"NotFound","message":"` + r.URL.Path + `"}}`))
		}
	}))
	defer srv.Close()

	c := &ChatApp{BaseURL: srv.URL, Email: "e@x", Password: "pw", AppID: "app", LicenseID: "42"}
	ctx := context.Background()

	id, err := c.Send(ctx, "+77014445566", "привет", "t-1")
	if err != nil || id != "12345" {
		t.Fatalf("send: id=%q err=%v", id, err)
	}
	if _, err := c.Send(ctx, "+77014445566", "привет", "t-1"); err != nil || logins.Load() != 1 {
		t.Fatalf("token must be reused: logins=%d err=%v", logins.Load(), err)
	}

	// Токен отозван раньше срока: клиент берёт новый по refresh-токену и повторяет отправку один раз.
	revoke.Store(true)
	if _, err := c.Send(ctx, "+77014445566", "привет", "t-1"); err != nil || refreshes.Load() != 1 || logins.Load() != 1 || sends.Load() != 3 {
		t.Fatalf("revoked: refreshes=%d logins=%d sends=%d err=%v", refreshes.Load(), logins.Load(), sends.Load(), err)
	}

	// Токен доступа истёк — обновляется по refresh-токену, без входа по паролю.
	c.mu.Lock()
	c.accessUntil = time.Now()
	c.mu.Unlock()
	if _, err := c.Send(ctx, "+77014445566", "привет", "t-1"); err != nil || refreshes.Load() != 2 || logins.Load() != 1 {
		t.Fatalf("refresh: refreshes=%d logins=%d err=%v", refreshes.Load(), logins.Load(), err)
	}
	// Истёк и refresh-токен — вход по паролю.
	c.mu.Lock()
	c.accessUntil, c.refreshUntil = time.Now(), time.Now()
	c.mu.Unlock()
	if _, err := c.Send(ctx, "+77014445566", "привет", "t-1"); err != nil || logins.Load() != 2 {
		t.Fatalf("expired refresh: logins=%d err=%v", logins.Load(), err)
	}

	if _, err := c.Send(ctx, "+77000000000", "привет", "t-1"); err == nil {
		t.Fatal("want error for unknown chat")
	}
	bad := &ChatApp{BaseURL: srv.URL, Email: "e@x", Password: "wrong", AppID: "app", LicenseID: "42"}
	if _, err := bad.Send(ctx, "+77014445566", "привет", "t-1"); err == nil {
		t.Fatal("want auth error")
	}
	if _, err := (&ChatApp{}).Send(ctx, "+7", "x", ""); err != ErrNotConfigured {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
}

func TestMessage(t *testing.T) {
	n := &Notifier{PublicURL: "https://tms.example.com/"}
	courier := "Ерлан Сапаров"
	o := orders.Order{ID: 7, TrackingCode: "ABCD2345", RecipientName: "Айгерим Нурланова",
		DeliveryAddress: "улица Достык, 5", Status: orders.StatusCreated}

	msg := n.Message("", o)
	for _, want := range []string{"Здравствуйте, Айгерим!", "№7", "улица Достык, 5", "https://tms.example.com/track/ABCD2345"} {
		if !strings.Contains(msg, want) {
			t.Errorf("created message %q has no %q", msg, want)
		}
	}
	if n.Message(orders.StatusAssigned, o) != "" {
		t.Error("unassign must not notify")
	}
	o.Status, o.CourierName = orders.StatusInTransit, &courier
	if msg := n.Message(orders.StatusPickedUp, o); !strings.Contains(msg, "Курьер Ерлан уже везёт") {
		t.Errorf("in transit: %q", msg)
	}
	if msg := (&Notifier{}).Message("", orders.Order{ID: 1, Status: orders.StatusCreated}); strings.Contains(msg, "Отслеживать") {
		t.Errorf("no link without PUBLIC_URL: %q", msg)
	}
	if backoff(1) != 30*time.Second || backoff(3) != 2*time.Minute || backoff(20) != 30*time.Minute {
		t.Error("backoff")
	}
}
