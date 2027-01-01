package demo

import (
	"context"
	"io"
	"os"
	"testing"

	"github.com/yerzat45/delivery/backend/internal/db"
)

// TestSeed: демо-данные создаются один раз, WhatsApp по ним не ставится в очередь.
func TestSeed(t *testing.T) {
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
	cleanup := func() {
		pool.Exec(ctx, `DELETE FROM orders WHERE sender_phone IN ('+77000000401', $1)`, clientPhone)
		pool.Exec(ctx, `DELETE FROM users WHERE login IN ($1, $2)`, dispatcherLogin, clientPhone)
		pool.Exec(ctx, `DELETE FROM couriers WHERE login IN ($1, $2)`, demoCouriers[0].login, demoCouriers[1].login)
	}
	cleanup()
	defer cleanup()

	if _, err := Seed(ctx, pool, "short", "", "", nil, io.Discard); err == nil {
		t.Fatal("want error for short password")
	}
	created, err := Seed(ctx, pool, "demo-password", "https://tms.example.com", "+77000000999", nil, io.Discard)
	if err != nil || !created {
		t.Fatalf("seed: created=%v err=%v", created, err)
	}
	var n, queued int
	pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE sender_phone IN ('+77000000401', $1)`, clientPhone).Scan(&n)
	pool.QueryRow(ctx, `SELECT count(*) FROM notifications nt JOIN orders o ON o.id = nt.order_id
		WHERE o.sender_phone IN ('+77000000401', $1) AND nt.channel = 'whatsapp' AND nt.state <> 'skipped'`, clientPhone).Scan(&queued)
	if n != len(demoOrders) || queued != 0 {
		t.Fatalf("orders=%d, whatsapp not skipped=%d", n, queued)
	}
	var other int
	pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE sender_phone IN ('+77000000401', $1)
		AND recipient_phone <> '+77000000999'`, clientPhone).Scan(&other)
	if other != 0 {
		t.Fatalf("recipient not applied to %d orders", other)
	}
	if created, err := Seed(ctx, pool, "demo-password", "", "", nil, io.Discard); err != nil || created {
		t.Fatalf("second seed must do nothing: created=%v err=%v", created, err)
	}
}
