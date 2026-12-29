package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/db"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// TestCourierApp: курьер видит только свои заявки и меняет статусы только по своим переходам.
func TestCourierApp(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}

	h := NewRouter(pool, Deps{Geocoder: fakeGeocoder{}})
	do := func(method, path string, body any, out any) int {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
		if out != nil {
			_ = json.Unmarshal(rec.Body.Bytes(), out)
		}
		return rec.Code
	}

	suffix := fmt.Sprintf("%07d", time.Now().UnixNano()%10_000_000)
	var me, other couriers.Courier
	do("POST", "/api/couriers", map[string]string{"full_name": "Я", "phone": "+7702" + suffix}, &me)
	do("POST", "/api/couriers", map[string]string{"full_name": "Другой", "phone": "+7703" + suffix}, &other)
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

	base := fmt.Sprintf("/api/courier/%d", me.ID)
	if code := do("GET", "/api/courier/999999999", nil, nil); code != 404 {
		t.Fatalf("unknown courier: %d", code)
	}

	var list struct{ Items []orders.Order }
	do("GET", base+"/orders", nil, &list)
	if len(list.Items) != 1 || list.Items[0].ID != mine.ID || fmt.Sprint(list.Items[0].NextStatuses) != "[picked_up]" {
		t.Fatalf("my orders: %+v", list.Items)
	}

	status := func(id int64, body map[string]any) int {
		return do("POST", fmt.Sprintf("%s/orders/%d/status", base, id), body, nil)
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

	do("GET", base+"/orders", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("active after close: %+v", list.Items)
	}
	do("GET", base+"/orders?closed=true", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Status != "failed" || len(list.Items[0].NextStatuses) != 0 {
		t.Fatalf("closed: %+v", list.Items)
	}
}
