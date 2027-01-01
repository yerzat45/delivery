package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/yerzat45/delivery/backend/internal/auth"
)

func TestAuth(t *testing.T) {
	env := newTestEnv(t)
	h := env.router(Deps{Geocoder: fakeGeocoder{}})
	call := func(token, method, path string, body any) (int, string) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, withToken(httptest.NewRequest(method, path, &buf), token))
		return rec.Code, rec.Body.String()
	}

	// Публичное — без токена.
	for _, p := range []string{"/health", "/api/health", "/api/track/NOSUCH99", "/api/config"} {
		if code, _ := call("", "GET", p, nil); code != 200 && code != 404 {
			t.Errorf("%s without token: %d", p, code)
		}
	}
	// Остальное — только с токеном.
	for _, p := range []string{"/api/orders", "/api/couriers", "/api/couriers/locations", "/api/geocode?q=x", "/api/courier/orders", "/api/auth/me"} {
		if code, _ := call("", "GET", p, nil); code != 401 {
			t.Errorf("%s without token: %d", p, code)
		}
	}

	if code, body := call(env.token, "GET", "/api/auth/me", nil); code != 200 || !strings.Contains(body, `"role":"dispatcher"`) {
		t.Fatalf("me: %d %s", code, body)
	}

	// Поддельные токены.
	var uid int64
	_ = env.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE role = 'dispatcher' ORDER BY id DESC LIMIT 1`).Scan(&uid)
	sign := func(method jwt.SigningMethod, key any, exp time.Time) string {
		tok := jwt.NewWithClaims(method, jwt.MapClaims{
			"sub": fmt.Sprint(uid), "role": "dispatcher", "iss": "tms", "exp": exp.Unix(), "iat": time.Now().Unix(),
		})
		s, err := tok.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	forged := map[string]string{
		"чужой ключ":   sign(jwt.SigningMethodHS256, []byte("another-secret-another-secret-12345"), time.Now().Add(time.Hour)),
		"просрочен":    sign(jwt.SigningMethodHS256, []byte(testSecret), time.Now().Add(-time.Minute)),
		"alg=none":     sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, time.Now().Add(time.Hour)),
		"мусор":        "not-a-jwt",
		"подпись цела": env.token[:len(env.token)-2] + "xx",
	}
	for name, tok := range forged {
		if code, _ := call(tok, "GET", "/api/orders", nil); code != 401 {
			t.Errorf("forged token (%s): %d", name, code)
		}
	}
	if code, _ := call(sign(jwt.SigningMethodHS256, []byte(testSecret), time.Now().Add(time.Hour)), "GET", "/api/orders", nil); code != 200 {
		t.Errorf("valid self-signed token must pass: %d", code)
	}

	// Неверный пароль и ограничение попыток.
	login := fmt.Sprintf("brute-%d", time.Now().UnixNano())
	if _, err := env.auth.EnsureDispatcher(context.Background(), login, "right-password", ""); err != nil {
		t.Fatal(err)
	}
	defer env.pool.Exec(context.Background(), `DELETE FROM users WHERE login = $1`, login)
	for i := 0; i < 5; i++ {
		if code, _ := call("", "POST", "/api/auth/login", map[string]string{"login": login, "password": "wrong"}); code != 401 {
			t.Fatalf("wrong password #%d: %d", i, code)
		}
	}
	if code, body := call("", "POST", "/api/auth/login", map[string]string{"login": login, "password": "right-password"}); code != 429 {
		t.Fatalf("after 5 failures must be locked: %d %s", code, body)
	}
	if code, _ := call("", "POST", "/api/auth/login", map[string]string{"login": "nobody-" + login, "password": "x"}); code != 401 {
		t.Fatalf("unknown login: %d", code)
	}
}

func TestNormalizeLoginAndLimiter(t *testing.T) {
	for in, want := range map[string]string{
		"8 (700) 123-45-67": "+77001234567",
		"+7 700 123 45 67":  "+77001234567",
		" Admin ":           "admin",
		"12345":             "12345",
	} {
		if got := auth.NormalizeLogin(in); got != want {
			t.Errorf("NormalizeLogin(%q) = %q, want %q", in, got, want)
		}
	}
	l := auth.NewLimiter(2, time.Minute)
	l.Fail("k")
	if ok, _ := l.Allowed("k"); !ok {
		t.Fatal("1 failure must be allowed")
	}
	l.Fail("k")
	if ok, wait := l.Allowed("k"); ok || wait <= 0 {
		t.Fatal("2 failures must block")
	}
	l.Reset("k")
	if ok, _ := l.Allowed("k"); !ok {
		t.Fatal("reset must unblock")
	}
}
