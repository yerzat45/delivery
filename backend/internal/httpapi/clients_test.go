package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yerzat45/delivery/backend/internal/auth"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// TestClientsList: диспетчер видит клиентов с числом заказов и заказы конкретного клиента;
// клиенту и без входа список недоступен.
func TestClientsList(t *testing.T) {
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

	suffix := fmt.Sprintf("%07d", time.Now().UnixNano()%10_000_000)
	phoneA, phoneB := "+7707"+suffix, "+7708"+suffix
	defer pool.Exec(ctx, `DELETE FROM users WHERE login = ANY($1)`, []string{phoneA, phoneB})
	var regA, regB loginResponse
	doAs("", "POST", "/api/auth/register", map[string]string{"full_name": "Клиент А", "phone": phoneA, "password": "client-pass"}, &regA)
	doAs("", "POST", "/api/auth/register", map[string]string{"full_name": "Клиент Б", "phone": phoneB, "password": "client-pass"}, &regB)
	if regA.Token == "" || regB.Token == "" {
		t.Fatal("register failed")
	}

	req := orderRequest{
		SenderName: "Клиент А", SenderPhone: phoneA, PickupAddress: "улица Кенесары, 40",
		RecipientName: "Айгерим", RecipientPhone: "+77014445566", DeliveryAddress: "проспект Республики, 10",
	}
	var o1, o2 orders.Order
	doAs(regA.Token, "POST", "/api/client/orders", req, &o1)
	doAs(regA.Token, "POST", "/api/client/orders", req, &o2)
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = ANY($1)`, []int64{o1.ID, o2.ID})
	if o1.ID == 0 || o2.ID == 0 {
		t.Fatal("client orders not created")
	}

	var list struct{ Items []auth.ClientSummary }
	if code := doAs(env.token, "GET", "/api/clients", nil, &list); code != 200 {
		t.Fatalf("list clients: %d", code)
	}
	byPhone := map[string]auth.ClientSummary{}
	for _, c := range list.Items {
		byPhone[c.Phone] = c
	}
	a, b := byPhone[phoneA], byPhone[phoneB]
	if a.ID != regA.User.ID || a.FullName != "Клиент А" || a.OrdersCount != 2 || a.LastOrderAt == nil || !a.IsActive {
		t.Fatalf("client A: %+v", a)
	}
	if b.ID != regB.User.ID || b.OrdersCount != 0 || b.LastOrderAt != nil {
		t.Fatalf("client B: %+v", b)
	}
	for _, c := range list.Items {
		if c.Phone == "" || c.Phone[0] != '+' {
			t.Fatalf("not a client in list: %+v", c)
		}
	}

	var ol struct{ Items []orders.Order }
	if code := doAs(env.token, "GET", fmt.Sprintf("/api/orders?client_id=%d", a.ID), nil, &ol); code != 200 ||
		len(ol.Items) != 2 || ol.Items[0].ID != o2.ID {
		t.Fatalf("orders of client A: %d %+v", code, ol.Items)
	}
	doAs(env.token, "GET", fmt.Sprintf("/api/orders?client_id=%d", b.ID), nil, &ol)
	if len(ol.Items) != 0 {
		t.Fatalf("orders of client B: %+v", ol.Items)
	}
	if code := doAs(env.token, "GET", "/api/orders?client_id=x", nil, nil); code != 400 {
		t.Fatalf("bad client_id: %d", code)
	}

	if code := doAs(regA.Token, "GET", "/api/clients", nil, nil); code != 403 {
		t.Fatalf("client -> clients list: %d", code)
	}
	if code := doAs("", "GET", "/api/clients", nil, nil); code != 401 {
		t.Fatalf("anonymous -> clients list: %d", code)
	}
}
