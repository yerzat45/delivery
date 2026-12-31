package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

// TestClientAndTake: клиент регистрируется и оформляет заказ, видит только свои заказы,
// курьеры видят его среди свободных, и взять заказ может только один из них.
func TestClientAndTake(t *testing.T) {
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
	phoneA, phoneB := "+7705"+suffix, "+7706"+suffix
	defer pool.Exec(ctx, `DELETE FROM users WHERE login = ANY($1)`, []string{phoneA, phoneB})

	// Регистрация: проверка полей, вход сразу, повтор телефона — 409.
	if code := doAs("", "POST", "/api/auth/register", map[string]string{"full_name": "", "phone": "123", "password": "short"}, nil); code != 422 {
		t.Fatalf("invalid register: %d", code)
	}
	var regA, regB loginResponse
	if code := doAs("", "POST", "/api/auth/register",
		map[string]string{"full_name": "Клиент А", "phone": "8 705 " + suffix, "password": "client-pass"}, &regA); code != 201 ||
		regA.User.Role != "client" || regA.User.Login != phoneA || regA.Token == "" {
		t.Fatalf("register A: %d %+v", code, regA)
	}
	if code := doAs("", "POST", "/api/auth/register",
		map[string]string{"full_name": "Другой", "phone": phoneA, "password": "client-pass"}, nil); code != 409 {
		t.Fatalf("duplicate phone: %d", code)
	}
	doAs("", "POST", "/api/auth/register", map[string]string{"full_name": "Клиент Б", "phone": phoneB, "password": "client-pass"}, &regB)
	var login loginResponse
	if code := doAs("", "POST", "/api/auth/login", map[string]string{"login": phoneA, "password": "client-pass"}, &login); code != 200 || login.User.Role != "client" {
		t.Fatalf("client login: %d", code)
	}
	clientA := func(method, path string, body any, out any) int {
		t.Helper()
		return doAs(regA.Token, method, path, body, out)
	}

	// Клиенту закрыты диспетчерская и раздел курьера, адрес проверять можно.
	if code := clientA("GET", "/api/orders", nil, nil); code != 403 {
		t.Fatalf("client -> dispatcher API: %d", code)
	}
	if code := clientA("GET", "/api/courier/orders/available", nil, nil); code != 403 {
		t.Fatalf("client -> courier API: %d", code)
	}
	if code := clientA("GET", "/api/geocode?q=Кенесары", nil, nil); code != 200 {
		t.Fatalf("client geocode: %d", code)
	}
	if code := do("GET", "/api/client/orders", nil, nil); code != 403 {
		t.Fatalf("dispatcher -> client API: %d", code)
	}

	req := orderRequest{
		SenderName: "Клиент А", SenderPhone: phoneA, PickupAddress: "улица Кенесары, 40",
		RecipientName: "Айгерим", RecipientPhone: "+77014445566", DeliveryAddress: "проспект Республики, 10",
	}
	var first, second orders.Order
	if code := clientA("POST", "/api/client/orders", req, &first); code != 201 || first.ClientID == nil || first.Status != "created" ||
		fmt.Sprint(first.NextStatuses) != "[cancelled]" || first.PickupLat == nil {
		t.Fatalf("client create: %d %+v", code, first)
	}
	clientA("POST", "/api/client/orders", req, &second)
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = ANY($1)`, []int64{first.ID, second.ID})

	// Свои заказы видит только владелец; диспетчер видит все и знает, кто оформил.
	var list struct{ Items []orders.Order }
	clientA("GET", "/api/client/orders", nil, &list)
	if len(list.Items) != 2 || list.Items[0].ID != second.ID {
		t.Fatalf("client A orders: %+v", list.Items)
	}
	doAs(regB.Token, "GET", "/api/client/orders", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("client B sees foreign orders: %+v", list.Items)
	}
	if code := doAs(regB.Token, "GET", fmt.Sprintf("/api/client/orders/%d/history", first.ID), nil, nil); code != 404 {
		t.Fatalf("foreign history: %d", code)
	}
	if code := doAs(regB.Token, "POST", fmt.Sprintf("/api/client/orders/%d/status", first.ID), map[string]string{"status": "cancelled"}, nil); code != 404 {
		t.Fatalf("foreign cancel: %d", code)
	}
	var seen orders.Order
	if code := do("GET", fmt.Sprintf("/api/orders/%d", first.ID), nil, &seen); code != 200 || seen.ClientName == nil || *seen.ClientName != "Клиент А" {
		t.Fatalf("dispatcher sees client order: %d %+v", code, seen)
	}

	// Клиент отменяет второй заказ, пока его никто не взял.
	if code := clientA("POST", fmt.Sprintf("/api/client/orders/%d/status", second.ID), map[string]string{"status": "delivered"}, nil); code != 409 {
		t.Fatalf("client delivered: %d", code)
	}
	if code := clientA("POST", fmt.Sprintf("/api/client/orders/%d/status", second.ID), map[string]string{"status": "cancelled"}, nil); code != 200 {
		t.Fatalf("client cancel: %d", code)
	}

	// Два курьера с учётными записями.
	var c1, c2 couriers.Courier
	do("POST", "/api/couriers", map[string]string{"full_name": "Курьер Один", "phone": "+7707" + suffix, "login": "one" + suffix}, &c1)
	do("POST", "/api/couriers", map[string]string{"full_name": "Курьер Два", "phone": "+7708" + suffix, "login": "two" + suffix}, &c2)
	defer pool.Exec(ctx, `DELETE FROM couriers WHERE id = ANY($1)`, []int64{c1.ID, c2.ID})
	tokens := make([]string, 2)
	for i, c := range []couriers.Courier{c1, c2} {
		do("PUT", fmt.Sprintf("/api/couriers/%d/password", c.ID), map[string]string{"password": "courier-pass"}, nil)
		var l loginResponse
		if code := doAs("", "POST", "/api/auth/login", map[string]string{"login": c.Phone, "password": "courier-pass"}, &l); code != 200 {
			t.Fatalf("courier login: %d", code)
		}
		tokens[i] = l.Token
	}

	// Свободные: созданный заказ есть (без телефонов), отменённого нет.
	doAs(tokens[0], "GET", "/api/courier/orders/available", nil, &list)
	var found *orders.Order
	for i := range list.Items {
		if list.Items[i].ID == second.ID {
			t.Fatalf("cancelled order is available")
		}
		if list.Items[i].ID == first.ID {
			found = &list.Items[i]
		}
	}
	if found == nil || found.SenderPhone != "" || found.RecipientPhone != "" || found.ClientID != nil {
		t.Fatalf("available: %+v", found)
	}
	if code := doAs(tokens[0], "POST", fmt.Sprintf("/api/courier/orders/%d/take", second.ID), nil, nil); code != 409 {
		t.Fatalf("take cancelled: %d", code)
	}

	// Оба курьера берут заказ одновременно: успешен ровно один.
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range tokens {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, withToken(httptest.NewRequest("POST", fmt.Sprintf("/api/courier/orders/%d/take", first.ID), nil), tokens[i]))
			codes[i] = rec.Code
		}(i)
	}
	wg.Wait()
	winner := -1
	for i, code := range codes {
		if code == 200 {
			winner = i
		}
	}
	if winner < 0 || codes[1-winner] != 409 {
		t.Fatalf("concurrent take: %v", codes)
	}
	var assigned int
	pool.QueryRow(ctx, `SELECT count(*) FROM order_status_history WHERE order_id = $1 AND to_status = 'assigned'`, first.ID).Scan(&assigned)
	if assigned != 1 {
		t.Fatalf("assigned history entries: %d", assigned)
	}

	// Победитель видит заказ у себя с телефонами и ведёт его до «Вручена».
	courier := func(method, path string, body any, out any) int {
		t.Helper()
		return doAs(tokens[winner], method, path, body, out)
	}
	courier("GET", "/api/courier/orders", nil, &list)
	if len(list.Items) != 1 || list.Items[0].ID != first.ID || list.Items[0].RecipientPhone == "" {
		t.Fatalf("winner orders: %+v", list.Items)
	}
	doAs(tokens[1-winner], "GET", "/api/courier/orders/available", nil, &list)
	for _, o := range list.Items {
		if o.ID == first.ID {
			t.Fatalf("taken order is still available")
		}
	}
	// Взятый заказ клиент уже не отменит.
	if code := clientA("POST", fmt.Sprintf("/api/client/orders/%d/status", first.ID), map[string]string{"status": "cancelled"}, nil); code != 409 {
		t.Fatalf("cancel taken: %d", code)
	}
	for _, s := range []string{"picked_up", "in_transit", "delivered"} {
		if code := courier("POST", fmt.Sprintf("/api/courier/orders/%d/status", first.ID), map[string]string{"status": s}, nil); code != 200 {
			t.Fatalf("%s: %d", s, code)
		}
	}

	// Клиент видит итог и историю.
	clientA("GET", "/api/client/orders", nil, &list)
	if list.Items[1].ID != first.ID || list.Items[1].Status != "delivered" || len(list.Items[1].NextStatuses) != 0 {
		t.Fatalf("client sees delivered: %+v", list.Items[1])
	}
	var hist struct{ Items []orders.HistoryEntry }
	clientA("GET", fmt.Sprintf("/api/client/orders/%d/history", first.ID), nil, &hist)
	if len(hist.Items) != 5 || hist.Items[4].ToStatus != "delivered" {
		t.Fatalf("client history: %+v", hist.Items)
	}

	// Снятый диспетчером курьер возвращает заказ в свободные.
	var third orders.Order
	clientA("POST", "/api/client/orders", req, &third)
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, third.ID)
	courier("POST", fmt.Sprintf("/api/courier/orders/%d/take", third.ID), nil, nil)
	if code := do("POST", fmt.Sprintf("/api/orders/%d/status", third.ID), map[string]any{"status": "created"}, nil); code != 200 {
		t.Fatalf("dispatcher unassign: %d", code)
	}
	if code := doAs(tokens[1-winner], "POST", fmt.Sprintf("/api/courier/orders/%d/take", third.ID), nil, nil); code != 200 {
		t.Fatalf("take after unassign: %d", code)
	}
}
