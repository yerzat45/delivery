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
	"github.com/yerzat45/delivery/backend/internal/routing"
)

// fakeRouter — маршрут по дорогам всегда 4200 м и 10 минут.
type fakeRouter struct{}

func (fakeRouter) Route(context.Context, routing.Point, routing.Point) (int, int, error) {
	return 4200, 600, nil
}

type liveResponse struct {
	Courier *liveTracking `json:"courier"`
}

// TestCourierLive: курьер присылает геопозицию, клиент видит его с момента «забран», получатель — только
// «в пути», диспетчер — на своей карте; после вручения точка удаляется.
func TestCourierLive(t *testing.T) {
	env := newTestEnv(t)
	pool := env.pool
	ctx := context.Background()
	h := env.router(Deps{Geocoder: fakeGeocoder{}, Router: fakeRouter{}})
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

	suffix := fmt.Sprintf("%07d", time.Now().UnixNano()%10_000_000)
	clientPhone, otherPhone := "+7711"+suffix, "+7712"+suffix
	defer pool.Exec(ctx, `DELETE FROM users WHERE login = ANY($1)`, []string{clientPhone, otherPhone})
	var client, other loginResponse
	doAs("", "POST", "/api/auth/register", map[string]string{"full_name": "Клиент", "phone": clientPhone, "password": "client-pass"}, &client)
	doAs("", "POST", "/api/auth/register", map[string]string{"full_name": "Чужой", "phone": otherPhone, "password": "client-pass"}, &other)
	if client.Token == "" || other.Token == "" {
		t.Fatal("register clients")
	}

	var c couriers.Courier
	doAs(env.token, "POST", "/api/couriers", map[string]string{"full_name": "Курьер Гео", "phone": "+7713" + suffix, "login": "geo" + suffix}, &c)
	defer pool.Exec(ctx, `DELETE FROM couriers WHERE id = $1`, c.ID)
	doAs(env.token, "PUT", fmt.Sprintf("/api/couriers/%d/password", c.ID), map[string]string{"password": "courier-pass"}, nil)
	var cl loginResponse
	doAs("", "POST", "/api/auth/login", map[string]string{"login": c.Phone, "password": "courier-pass"}, &cl)
	courier := cl.Token

	var o orders.Order
	if code := doAs(client.Token, "POST", "/api/client/orders", orderRequest{
		SenderName: "Клиент", SenderPhone: clientPhone, PickupAddress: "улица Кенесары, 40",
		RecipientName: "Айгерим", RecipientPhone: "+77014445566", DeliveryAddress: "проспект Республики, 10",
	}, &o); code != 201 {
		t.Fatalf("create order: %d", code)
	}
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, o.ID)

	point := map[string]float64{"lat": 51.13, "lon": 71.43, "accuracy": 12}
	var saved map[string]bool
	// Только курьеру; неверные координаты — 422.
	if code := doAs(client.Token, "POST", "/api/courier/location", point, nil); code != 403 {
		t.Fatalf("client posts location: %d", code)
	}
	if code := doAs(courier, "POST", "/api/courier/location", map[string]float64{"lat": 95, "lon": 71}, nil); code != 422 {
		t.Fatalf("invalid lat: %d", code)
	}
	if code := doAs(courier, "POST", "/api/courier/location", map[string]any{"lon": 71.4}, nil); code != 422 {
		t.Fatalf("missing lat: %d", code)
	}

	// Заказ только взят — точка не нужна и не хранится.
	doAs(courier, "POST", fmt.Sprintf("/api/courier/orders/%d/take", o.ID), nil, nil)
	if code := doAs(courier, "POST", "/api/courier/location", point, &saved); code != 200 || saved["tracking"] {
		t.Fatalf("location while assigned: %d %v", code, saved)
	}
	tracking := fmt.Sprintf("/api/client/orders/%d/tracking", o.ID)
	var live liveResponse
	if code := doAs(client.Token, "GET", tracking, nil, &live); code != 200 || live.Courier != nil {
		t.Fatalf("client tracking while assigned: %d %+v", code, live.Courier)
	}

	// Забран: клиент видит курьера и расстояние по дороге, получатель — ещё нет.
	doAs(courier, "POST", fmt.Sprintf("/api/courier/orders/%d/status", o.ID), map[string]string{"status": "picked_up"}, nil)
	if code := doAs(courier, "POST", "/api/courier/location", point, &saved); code != 200 || !saved["tracking"] {
		t.Fatalf("location while picked up: %d %v", code, saved)
	}
	doAs(client.Token, "GET", tracking, nil, &live)
	if live.Courier == nil || live.Courier.Lat != 51.13 || live.Courier.Meters != 4200 || !live.Courier.ByRoad ||
		live.Courier.Seconds == nil || *live.Courier.Seconds != 600 || live.Courier.DeliveryLat != 51.1 {
		t.Fatalf("client tracking: %+v", live.Courier)
	}
	if code := doAs(other.Token, "GET", tracking, nil, nil); code != 404 {
		t.Fatalf("foreign tracking: %d", code)
	}
	var track trackResponse
	doAs("", "GET", "/api/track/"+o.TrackingCode, nil, &track)
	if track.Courier != nil {
		t.Fatalf("recipient sees courier before in transit: %+v", track.Courier)
	}

	// В пути: видит и получатель; диспетчер видит курьера на карте.
	doAs(courier, "POST", fmt.Sprintf("/api/courier/orders/%d/status", o.ID), map[string]string{"status": "in_transit"}, nil)
	doAs("", "GET", "/api/track/"+o.TrackingCode, nil, &track)
	if track.Courier == nil || track.Courier.Meters != 4200 || track.Courier.Lon != 71.43 {
		t.Fatalf("recipient tracking: %+v", track.Courier)
	}
	var locs struct{ Items []couriers.Location }
	doAs(env.token, "GET", "/api/couriers/locations", nil, &locs)
	found := false
	for _, l := range locs.Items {
		found = found || (l.CourierID == c.ID && l.CourierName == "Курьер Гео" && l.Lat == 51.13)
	}
	if !found {
		t.Fatalf("dispatcher locations: %+v", locs.Items)
	}
	if code := doAs(client.Token, "GET", "/api/couriers/locations", nil, nil); code != 403 {
		t.Fatalf("client -> courier locations: %d", code)
	}

	// Устаревшая точка не показывается.
	pool.Exec(ctx, `UPDATE courier_locations SET recorded_at = now() - interval '20 minutes' WHERE courier_id = $1`, c.ID)
	doAs("", "GET", "/api/track/"+o.TrackingCode, nil, &track)
	if track.Courier != nil {
		t.Fatalf("stale location is shown: %+v", track.Courier)
	}
	doAs(courier, "POST", "/api/courier/location", point, nil)

	// Вручено: точка удалена, никому не видна.
	doAs(courier, "POST", fmt.Sprintf("/api/courier/orders/%d/status", o.ID), map[string]string{"status": "delivered"}, nil)
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM courier_locations WHERE courier_id = $1`, c.ID).Scan(&n)
	if n != 0 {
		t.Fatalf("location kept after delivery")
	}
	doAs(client.Token, "GET", tracking, nil, &live)
	doAs("", "GET", "/api/track/"+o.TrackingCode, nil, &track)
	if live.Courier != nil || track.Courier != nil {
		t.Fatalf("courier shown after delivery")
	}
}
