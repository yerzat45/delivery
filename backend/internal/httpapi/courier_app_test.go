package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// TestCourierApp: курьер видит только свои заявки и меняет статусы только по своим переходам.
func TestCourierApp(t *testing.T) {
	env := newTestEnv(t)
	pool := env.pool
	ctx := context.Background()

	h := env.router(Deps{Geocoder: fakeGeocoder{}})
	doAs := func(token, method, path string, body any, out any) int {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, withToken(httptest.NewRequest(method, path, &buf), token))
		if out != nil {
			_ = json.Unmarshal(rec.Body.Bytes(), out)
		}
		return rec.Code
	}
	do := func(method, path string, body any, out any) int {
		t.Helper()
		return doAs(env.token, method, path, body, out)
	}

	suffix := fmt.Sprintf("%07d", time.Now().UnixNano()%10_000_000)
	var me, other couriers.Courier
	do("POST", "/api/couriers", map[string]string{"full_name": "Я", "phone": "+7702" + suffix, "login": "me" + suffix}, &me)
	do("POST", "/api/couriers", map[string]string{"full_name": "Другой", "phone": "+7703" + suffix, "login": "other" + suffix}, &other)
	defer pool.Exec(ctx, `DELETE FROM couriers WHERE id = ANY($1)`, []int64{me.ID, other.ID})

	req := orderRequest{
		SenderName: "Склад", SenderPhone: "+77001112233", PickupAddress: "улица Кенесары, 40",
		RecipientName: "Айгерим", RecipientPhone: "+77014445566", DeliveryAddress: "проспект Республики, 10",
	}
	var mine, foreign, unassigned orders.Order
	do("POST", "/api/orders", req, &mine)
	do("POST", "/api/orders", req, &foreign)
	do("POST", "/api/orders", req, &unassigned)
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = ANY($1)`, []int64{mine.ID, foreign.ID, unassigned.ID})
	do("POST", fmt.Sprintf("/api/orders/%d/status", mine.ID), map[string]any{"status": "assigned", "courier_id": me.ID}, nil)
	do("POST", fmt.Sprintf("/api/orders/%d/status", foreign.ID), map[string]any{"status": "assigned", "courier_id": other.ID}, nil)

	// Диспетчер выдаёт курьеру пароль, курьер входит по телефону (в любом формате).
	if code := do("PUT", fmt.Sprintf("/api/couriers/%d/password", me.ID), map[string]string{"password": "short"}, nil); code != 422 {
		t.Fatalf("weak password: %d", code)
	}
	if code := do("PUT", fmt.Sprintf("/api/couriers/%d/password", me.ID), map[string]string{"password": "courier-pass"}, nil); code != 204 {
		t.Fatalf("set password: %d", code)
	}
	var login loginResponse
	phoneFormatted := "8 (702) " + suffix[:3] + "-" + suffix[3:5] + "-" + suffix[5:]
	if code := doAs("", "POST", "/api/auth/login", map[string]string{"login": phoneFormatted, "password": "courier-pass"}, &login); code != 200 || login.User.Role != "courier" {
		t.Fatalf("courier login: %d %+v", code, login)
	}
	courier := func(method, path string, body any, out any) int {
		t.Helper()
		return doAs(login.Token, method, path, body, out)
	}
	// Курьеру закрыта диспетчерская, диспетчеру — мобильная часть курьера.
	if code := courier("GET", "/api/orders", nil, nil); code != 403 {
		t.Fatalf("courier -> dispatcher API: %d", code)
	}
	if code := do("GET", "/api/courier/orders", nil, nil); code != 403 {
		t.Fatalf("dispatcher -> courier API: %d", code)
	}
	var profile couriers.Courier
	if code := courier("GET", "/api/courier", nil, &profile); code != 200 || profile.ID != me.ID {
		t.Fatalf("courier profile: %d %+v", code, profile)
	}
	base := "/api/courier"

	var list struct{ Items []orders.Order }
	courier("GET", base+"/orders", nil, &list)
	if len(list.Items) != 1 || list.Items[0].ID != mine.ID || fmt.Sprint(list.Items[0].NextStatuses) != "[picked_up]" {
		t.Fatalf("my orders: %+v", list.Items)
	}

	status := func(id int64, body map[string]any) int {
		return courier("POST", fmt.Sprintf("%s/orders/%d/status", base, id), body, nil)
	}
	if code := status(foreign.ID, map[string]any{"status": "picked_up"}); code != 404 {
		t.Fatalf("foreign order: %d", code)
	}
	if code := status(unassigned.ID, map[string]any{"status": "picked_up"}); code != 404 {
		t.Fatalf("unassigned order: %d", code)
	}
	// Отменять и снимать себя курьер не может.
	if code := status(mine.ID, map[string]any{"status": "cancelled"}); code != 409 {
		t.Fatalf("courier cancel: %d", code)
	}
	if code := status(mine.ID, map[string]any{"status": "created"}); code != 409 {
		t.Fatalf("courier unassign: %d", code)
	}
	for _, s := range []string{"picked_up", "in_transit"} {
		if code := status(mine.ID, map[string]any{"status": s}); code != 200 {
			t.Fatalf("%s: %d", s, code)
		}
	}
	if code := status(mine.ID, map[string]any{"status": "failed"}); code != 422 {
		t.Fatalf("failed without reason: %d", code)
	}
	if code := status(mine.ID, map[string]any{"status": "failed", "comment": "Получатель не отвечает"}); code != 200 {
		t.Fatalf("failed with reason: %d", code)
	}

	courier("GET", base+"/orders", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("active after close: %+v", list.Items)
	}
	courier("GET", base+"/orders?closed=true", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Status != "failed" || len(list.Items[0].NextStatuses) != 0 {
		t.Fatalf("closed: %+v", list.Items)
	}

	// Отключённый курьер теряет доступ сразу, не дожидаясь срока токена.
	if code := do("PATCH", fmt.Sprintf("/api/couriers/%d", me.ID), map[string]any{"is_active": false}, nil); code != 200 {
		t.Fatalf("deactivate: %d", code)
	}
	if code := courier("GET", "/api/courier/orders", nil, nil); code != 401 {
		t.Fatalf("deactivated courier token: %d", code)
	}
	if code := doAs("", "POST", "/api/auth/login", map[string]string{"login": "+7702" + suffix, "password": "courier-pass"}, nil); code != 401 {
		t.Fatalf("deactivated courier login: %d", code)
	}
}
