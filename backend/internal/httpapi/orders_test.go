package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yerzat45/delivery/backend/internal/db"
	"github.com/yerzat45/delivery/backend/internal/geocode"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"+7 (700) 123-45-67": "+77001234567",
		"8 700 123 45 67":    "+77001234567",
		"77001234567":        "+77001234567",
		"12345":              "",
		"+7 700 abc":         "",
		"":                   "",
	}
	for in, want := range cases {
		got, ok := normalizePhone(in)
		if ok != (want != "") || got != want {
			t.Errorf("normalizePhone(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestValidateCreate(t *testing.T) {
	_, fields := validateFields(orderRequest{SenderPhone: "123"})
	for _, f := range []string{"sender_name", "sender_phone", "pickup_address", "recipient_name", "recipient_phone", "delivery_address"} {
		if fields[f] == "" {
			t.Errorf("expected error for %s", f)
		}
	}
	if _, ok := fields["comment"]; ok {
		t.Errorf("comment is optional")
	}
}

// fakeGeocoder находит любой адрес, кроме содержащего «нет такого».
type fakeGeocoder struct{}

func (fakeGeocoder) Geocode(_ context.Context, q string) ([]geocode.Result, error) {
	if strings.Contains(q, "нет такого") {
		return nil, geocode.ErrNotFound
	}
	return []geocode.Result{{Address: "Астана, " + q, Lat: 51.1, Lon: 71.4}}, nil
}

// TestOrdersAPI работает с настоящей БД: задайте TEST_DATABASE_URL, например
// postgres://tms:tms@localhost:5433/tms?sslmode=disable
func TestOrdersAPI(t *testing.T) {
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
	do := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
		return rec
	}

	req := orderRequest{
		SenderName: "Магазин «Цветы»", SenderPhone: "8 700 111 22 33", PickupAddress: "улица Кенесары, 40",
		RecipientName: "Айгерим", RecipientPhone: "+7 701 444 55 66", DeliveryAddress: "проспект Республики, 10",
		Comment: "Позвонить за 10 минут",
	}

	rec := do(http.MethodPost, "/api/orders", req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var created orders.Order
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Status != orders.StatusCreated || len(created.TrackingCode) != 8 ||
		created.SenderPhone != "+77001112233" || created.PickupLat == nil || *created.PickupLat != 51.1 {
		t.Fatalf("unexpected order: %+v", created)
	}
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, created.ID)

	var hist int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM order_status_history WHERE order_id = $1 AND from_status IS NULL AND to_status = 'created'`, created.ID).Scan(&hist)
	if hist != 1 {
		t.Fatalf("history rows: %d", hist)
	}

	bad := req
	bad.DeliveryAddress = "нет такого адреса"
	if rec := do(http.MethodPost, "/api/orders", bad); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "delivery_address") {
		t.Fatalf("not found address: %d %s", rec.Code, rec.Body)
	}

	rec = do(http.MethodGet, "/api/orders?status=created", nil)
	var list struct{ Items []orders.Order }
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if rec.Code != http.StatusOK || len(list.Items) == 0 || list.Items[0].ID != created.ID {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	if rec := do(http.MethodGet, "/api/orders/"+jsonNumber(created.ID), nil); rec.Code != http.StatusOK {
		t.Fatalf("get: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/orders/999999999", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("get missing: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/geocode?q=нет+такого", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("geocode missing: %d", rec.Code)
	}
}

func jsonNumber(id int64) string {
	b, _ := json.Marshal(id)
	return string(b)
}
