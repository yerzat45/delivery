package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yerzat45/delivery/backend/internal/couriers"
	"github.com/yerzat45/delivery/backend/internal/db"
	"github.com/yerzat45/delivery/backend/internal/notify"
	"github.com/yerzat45/delivery/backend/internal/orders"
)

type fakeSender struct {
	sent []string
	err  error
}

func (s *fakeSender) Send(_ context.Context, phone, text, _ string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	s.sent = append(s.sent, phone+": "+text)
	return fmt.Sprint(len(s.sent)), nil
}

// TestNotificationsAndTracking: уведомления пишутся при смене статуса, воркер отправляет WhatsApp,
// страница отслеживания отдаёт только публичные данные. Нужна БД: TEST_DATABASE_URL.
func TestNotificationsAndTracking(t *testing.T) {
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
	// Чужие уведомления из очереди в тесте не трогаем: работаем только со своей заявкой.
	h := NewRouter(pool, Deps{Geocoder: fakeGeocoder{}, Notifier: &notify.Notifier{PublicURL: "https://tms.test"}})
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

	var c couriers.Courier
	do("POST", "/api/couriers", map[string]string{"full_name": "Ерлан Сапаров", "phone": fmt.Sprintf("+7704%07d", time.Now().UnixNano()%10_000_000)}, &c)
	defer pool.Exec(ctx, `DELETE FROM couriers WHERE id = $1`, c.ID)
	var o orders.Order
	do("POST", "/api/orders", orderRequest{
		SenderName: "Склад", SenderPhone: "+77001112233", PickupAddress: "улица Кенесары, 40",
		RecipientName: "Айгерим Нурланова", RecipientPhone: "+77014445566", DeliveryAddress: "улица Достык, 5",
	}, &o)
	defer pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, o.ID)
	st := func(body map[string]any) {
		t.Helper()
		if code := do("POST", fmt.Sprintf("/api/orders/%d/status", o.ID), body, nil); code != 200 {
			t.Fatalf("status %v: %d", body, code)
		}
	}
	st(map[string]any{"status": "assigned", "courier_id": c.ID})
	st(map[string]any{"status": "created"}) // снять курьера — без уведомления
	st(map[string]any{"status": "assigned", "courier_id": c.ID})
	st(map[string]any{"status": "picked_up"})
	st(map[string]any{"status": "in_transit"})

	var log struct{ Items []notify.Notification }
	do("GET", fmt.Sprintf("/api/orders/%d/notifications", o.ID), nil, &log)
	var web, wa []notify.Notification
	for _, n := range log.Items {
		if n.Channel == "web" {
			web = append(web, n)
		} else {
			wa = append(wa, n)
		}
	}
	// web: created, assigned, assigned, picked_up, in_transit; whatsapp: created, in_transit
	if len(web) != 5 || len(wa) != 2 || wa[0].State != "queued" || wa[0].Recipient != "+77014445566" {
		t.Fatalf("notifications: %+v", log.Items)
	}
	if !strings.Contains(wa[0].Text, "https://tms.test/track/"+o.TrackingCode) {
		t.Fatalf("no tracking link: %q", wa[0].Text)
	}

	// Воркер: сбой ChatApp — попытка откладывается, потом отправка.
	sender := &fakeSender{err: errors.New("chatapp down")}
	w := &notify.Worker{Pool: pool, Sender: sender, MaxAttempts: 2}
	onlyMine := func() {
		// Чтобы воркер не взял чужие уведомления из общей БД, временно сдвигаем их срок.
		_, _ = pool.Exec(ctx, `UPDATE notifications SET next_attempt_at = next_attempt_at + interval '100 years'
			WHERE state = 'queued' AND order_id <> $1`, o.ID)
	}
	restore := func() {
		_, _ = pool.Exec(ctx, `UPDATE notifications SET next_attempt_at = next_attempt_at - interval '100 years'
			WHERE state = 'queued' AND order_id <> $1 AND next_attempt_at > now() + interval '50 years'`, o.ID)
	}
	onlyMine()
	defer restore()

	if n, err := w.RunOnce(ctx); err != nil || n != 2 {
		t.Fatalf("run with error: n=%d err=%v", n, err)
	}
	var state string
	var attempts int
	_ = pool.QueryRow(ctx, `SELECT state, attempts FROM notifications WHERE id = $1`, wa[0].ID).Scan(&state, &attempts)
	if state != "queued" || attempts != 1 {
		t.Fatalf("after failure: %s %d", state, attempts)
	}
	if n, _ := w.RunOnce(ctx); n != 0 {
		t.Fatalf("backoff must postpone retry, sent %d", n)
	}
	_, _ = pool.Exec(ctx, `UPDATE notifications SET next_attempt_at = now() WHERE order_id = $1 AND state = 'queued'`, o.ID)
	sender.err = nil
	if n, err := w.RunOnce(ctx); err != nil || n != 2 || len(sender.sent) != 2 {
		t.Fatalf("send: n=%d err=%v sent=%v", n, err, sender.sent)
	}
	_ = pool.QueryRow(ctx, `SELECT state, attempts FROM notifications WHERE id = $1`, wa[0].ID).Scan(&state, &attempts)
	if state != "sent" || attempts != 2 {
		t.Fatalf("after send: %s %d", state, attempts)
	}

	// Без настроек ChatApp — skipped; после MaxAttempts неудач — failed.
	st(map[string]any{"status": "delivered"})
	onlyMine()
	if _, err := (&notify.Worker{Pool: pool, Sender: &notify.ChatApp{}}).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	_ = pool.QueryRow(ctx, `SELECT state FROM notifications WHERE order_id = $1 AND channel = 'whatsapp' AND event = 'delivered'`, o.ID).Scan(&state)
	if state != "skipped" {
		t.Fatalf("not configured: %s", state)
	}

	// Публичная страница: без телефонов, имя только первое, переназначения схлопнуты.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/track/"+strings.ToLower(o.TrackingCode), nil))
	body := rec.Body.String()
	if rec.Code != 200 || strings.Contains(body, "+7701") || strings.Contains(body, "+7700") || strings.Contains(body, "Нурланова") {
		t.Fatalf("track: %d %s", rec.Code, body)
	}
	var tr trackResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &tr)
	var statuses []string
	for _, e := range tr.Timeline {
		statuses = append(statuses, e.Status)
	}
	if strings.Join(statuses, ",") != "created,assigned,picked_up,in_transit,delivered" || len(tr.Messages) != 6 || tr.CourierName != "" {
		t.Fatalf("track response: %v %d %q", statuses, len(tr.Messages), tr.CourierName)
	}
	if code := do("GET", "/api/track/NOSUCH99", nil, nil); code != 404 {
		t.Fatalf("unknown code: %d", code)
	}
}
