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

	"github.com/yerzat45/delivery/backend/internal/couriers"
)

// TestCourierLogin: курьер входит и по логину, и по телефону; логин уникален и не похож на телефон.
func TestCourierLogin(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	h := env.router(Deps{Geocoder: fakeGeocoder{}})
	do := func(method, path string, body any, out any) int {
		t.Helper()
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(body)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, env.req(method, path, &buf))
		if out != nil {
			_ = json.Unmarshal(rec.Body.Bytes(), out)
		}
		return rec.Code
	}
	login := func(name string) (int, loginResponse) {
		t.Helper()
		var l loginResponse
		code := do("POST", "/api/auth/login", map[string]string{"login": name, "password": "courier-pass"}, &l)
		return code, l
	}

	suffix := fmt.Sprintf("%07d", time.Now().UnixNano()%10_000_000)
	var c, other couriers.Courier
	if code := do("POST", "/api/couriers", map[string]string{"full_name": "А", "phone": "+7705" + suffix, "login": " Ivan." + suffix}, &c); code != 201 || c.Login != "ivan."+suffix {
		t.Fatalf("create: %d %+v", code, c)
	}
	defer env.pool.Exec(ctx, `DELETE FROM couriers WHERE id = $1`, c.ID)
	if code := do("POST", "/api/couriers", map[string]string{"full_name": "Б", "phone": "+7706" + suffix, "login": "petr" + suffix}, &other); code != 201 {
		t.Fatalf("create other: %d", code)
	}
	defer env.pool.Exec(ctx, `DELETE FROM couriers WHERE id = $1`, other.ID)

	var dispatcher string
	if err := env.pool.QueryRow(ctx, `SELECT login FROM users WHERE role = 'dispatcher' ORDER BY id DESC LIMIT 1`).Scan(&dispatcher); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "ab", "77051234567", "+7705" + suffix, "7ivan", "иван", "a b c", strings.Repeat("a", 33), "IVAN." + suffix, dispatcher} {
		var e struct {
			Fields map[string]string `json:"fields"`
		}
		if code := do("POST", "/api/couriers", map[string]string{"full_name": "В", "phone": "+7709" + suffix, "login": bad}, &e); code != 422 || e.Fields["login"] == "" {
			t.Errorf("create with login %q: %d %v", bad, code, e.Fields)
		}
		if code := do("PATCH", fmt.Sprintf("/api/couriers/%d", other.ID), map[string]string{"login": bad}, nil); code != 422 {
			t.Errorf("update to login %q: %d", bad, code)
		}
	}

	if code := do("PUT", fmt.Sprintf("/api/couriers/%d/password", c.ID), map[string]string{"password": "courier-pass"}, nil); code != 204 {
		t.Fatalf("set password: %d", code)
	}
	for _, name := range []string{"ivan." + suffix, " IVAN." + suffix + " ", "8705" + suffix, "+7 705 " + suffix} {
		if code, l := login(name); code != 200 || l.User.CourierID == nil || *l.User.CourierID != c.ID {
			t.Errorf("login as %q: %d %+v", name, code, l.User)
		}
	}

	// Смена логина и телефона: старые перестают работать, пароль сохраняется.
	if code := do("PATCH", fmt.Sprintf("/api/couriers/%d", c.ID), map[string]string{"login": "new" + suffix, "phone": "+7771" + suffix}, &c); code != 200 || c.Login != "new"+suffix {
		t.Fatalf("update: %d %+v", code, c)
	}
	for name, want := range map[string]int{"new" + suffix: 200, "8771" + suffix: 200, "ivan." + suffix: 401, "8705" + suffix: 401} {
		if code, _ := login(name); code != want {
			t.Errorf("after update login as %q: %d, want %d", name, code, want)
		}
	}
	// Тот же логин при сохранении без изменений — не конфликт.
	if code := do("PATCH", fmt.Sprintf("/api/couriers/%d", c.ID), map[string]string{"login": "new" + suffix, "full_name": "Г"}, nil); code != 200 {
		t.Errorf("same login: %d", code)
	}

	// Курьер, заведённый до появления логинов: входит по телефону.
	if _, err := env.pool.Exec(ctx, `UPDATE couriers SET login = NULL WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := login("8771" + suffix); code != 200 {
		t.Errorf("courier without login: %d", code)
	}
}
