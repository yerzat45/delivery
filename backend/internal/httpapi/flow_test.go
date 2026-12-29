package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/db"
	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// TestOrderLifecycle: редактирование, назначение курьера, смены статусов и история.
// Нужна настоящая БД: TEST_DATABASE_URL.
func TestOrderLifecycle(t *testing.T) {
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

	geo := &countingGeocoder{}
	h := NewRouter(pool, Deps{Geocoder: geo, Map: MapConfig{MapGLKey: "map-key", City: "Астана"}})
	do := func(method, path string, body any, out any) int {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
			}
		}
		return rec.Code
	}

	// Курьеры.
	phone := fmt.Sprintf("+7700%07d", time.Now().UnixNano()%10_000_000)
	var c1, c2 couriers.Courier
	if code := do("POST", "/api/couriers", map[string]string{"full_name": "Ерлан", "phone": phone}, &c1); code != 201 {
		t.Fatalf("create courier: %d", code)
	}
	defer pool.Exec(ctx, `DELETE FROM couriers WHERE id = $1`, c1.ID)
	if code := do("POST", "/api/couriers", map[string]string{"full_name": "Дубль", "phone": phone}, nil); code != 422 {
		t.Fatalf("duplicate phone: %d", code)
	}
	phone2 := "+7701" + phone[5:]
	do("POST", "/api/couriers", map[string]string{"full_name": "Сауле", "phone": phone2}, &c2)
	defer pool.Exec(ctx, `DELETE FROM couriers WHERE id = $1`, c2.ID)

	// Заявка.
	var o orders.Order
	req := orderRequest{
		SenderName: "Склад", SenderPhone: "+77001112233", PickupAddress: "улица Кенесары, 40",
		RecipientName: "Айгерим", RecipientPhone: "+77014445566", DeliveryAddress: "проспект Республики, 10",
	}
	if code := do("POST", "/api/orders", req, &o); code != 201 {
		t.Fatalf("create order: %d", code)
	}
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, o.ID)
	base := fmt.Sprintf("/api/orders/%d", o.ID)
	if geo.calls != 2 {
		t.Fatalf("geocoder calls on create: %d", geo.calls)
	}

	// Редактирование: адрес забора не менялся — геокодер вызывается только для нового адреса доставки.
	req.DeliveryAddress = "проспект Абая, 1"
	req.Comment = "Домофон 12"
	if code := do("PUT", base, req, &o); code != 200 || o.Comment != "Домофон 12" || o.DeliveryAddress != "проспект Абая, 1" {
		t.Fatalf("update: %d %+v", code, o)
	}
	if geo.calls != 3 {
		t.Fatalf("geocoder calls after update: %d", geo.calls)
	}

	// Без курьера назначить нельзя, сразу «Вручена» — тоже.
	if code := do("POST", base+"/status", map[string]any{"status": "assigned"}, nil); code != 422 {
		t.Fatalf("assign without courier: %d", code)
	}
	if code := do("POST", base+"/status", map[string]any{"status": "delivered"}, nil); code != 409 {
		t.Fatalf("created -> delivered: %d", code)
	}

	steps := []map[string]any{
		{"status": "assigned", "courier_id": c1.ID},
		{"status": "assigned", "courier_id": c2.ID, "comment": "переназначен"},
		{"status": "picked_up"},
		{"status": "in_transit"},
		{"status": "delivered", "comment": "вручено лично"},
	}
	for _, st := range steps {
		if code := do("POST", base+"/status", st, &o); code != 200 || o.Status != st["status"] {
			t.Fatalf("status %v: %d %+v", st, code, o)
		}
	}
	if o.CourierName == nil || *o.CourierName != "Сауле" || len(o.NextStatuses) != 0 {
		t.Fatalf("final order: %+v", o)
	}

	// Закрытую заявку не изменить.
	if code := do("PUT", base, req, nil); code != 409 {
		t.Fatalf("update closed: %d", code)
	}
	if code := do("POST", base+"/status", map[string]any{"status": "cancelled"}, nil); code != 409 {
		t.Fatalf("cancel closed: %d", code)
	}

	var hist struct{ Items []orders.HistoryEntry }
	do("GET", base+"/history", nil, &hist)
	want := []string{"created", "assigned", "assigned", "picked_up", "in_transit", "delivered"}
	if len(hist.Items) != len(want) {
		t.Fatalf("history: %+v", hist.Items)
	}
	for i, hItem := range hist.Items {
		if hItem.ToStatus != want[i] {
			t.Fatalf("history[%d] = %s, want %s", i, hItem.ToStatus, want[i])
		}
	}
	if hist.Items[2].Comment != "переназначен" || hist.Items[2].CourierID == nil || *hist.Items[2].CourierID != c2.ID {
		t.Fatalf("reassign history: %+v", hist.Items[2])
	}

	// Отключение курьера: с активной заявкой нельзя.
	var o2 orders.Order
	do("POST", "/api/orders", req, &o2)
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, o2.ID)
	do("POST", fmt.Sprintf("/api/orders/%d/status", o2.ID), map[string]any{"status": "assigned", "courier_id": c1.ID}, nil)
	if code := do("PATCH", fmt.Sprintf("/api/couriers/%d", c1.ID), map[string]any{"is_active": false}, nil); code != 409 {
		t.Fatalf("deactivate busy courier: %d", code)
	}
	// Снимаем курьера (assigned → created) — теперь можно.
	if code := do("POST", fmt.Sprintf("/api/orders/%d/status", o2.ID), map[string]any{"status": "created"}, &o2); code != 200 || o2.CourierID != nil {
		t.Fatalf("unassign: %d %+v", code, o2)
	}
	var c couriers.Courier
	if code := do("PATCH", fmt.Sprintf("/api/couriers/%d", c1.ID), map[string]any{"is_active": false}, &c); code != 200 || c.IsActive {
		t.Fatalf("deactivate: %d %+v", code, c)
	}
	if code := do("POST", fmt.Sprintf("/api/orders/%d/status", o2.ID), map[string]any{"status": "assigned", "courier_id": c1.ID}, nil); code != 422 {
		t.Fatalf("assign inactive: %d", code)
	}

	var active struct{ Items []orders.Order }
	do("GET", "/api/orders?active=true&limit=500", nil, &active)
	for _, it := range active.Items {
		if it.ID == o.ID {
			t.Fatalf("delivered order in active list")
		}
	}

	var cfg struct {
		MapGLKey  string      `json:"mapgl_key"`
		MapCenter *[2]float64 `json:"map_center"`
	}
	do("GET", "/api/config", nil, &cfg)
	if cfg.MapGLKey != "map-key" || cfg.MapCenter == nil || cfg.MapCenter[0] != 71.4 {
		t.Fatalf("config: %+v", cfg)
	}

	if code := do("GET", "/api/orders/abc", nil, nil); code != http.StatusNotFound {
		t.Fatalf("bad id: %d", code)
	}
}

type countingGeocoder struct {
	fakeGeocoder
	calls int
}

func (g *countingGeocoder) Geocode(ctx context.Context, q string) ([]geocode.Result, error) {
	g.calls++
	return g.fakeGeocoder.Geocode(ctx, q)
}
