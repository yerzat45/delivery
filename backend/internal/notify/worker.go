package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Worker отправляет WhatsApp-уведомления из очереди notifications.
type Worker struct {
	Pool   *pgxpool.Pool
	Sender Sender
	// Interval — пауза между проходами очереди.
	Interval time.Duration
	// MaxAttempts — после стольких неудач уведомление помечается failed.
	MaxAttempts int
}

// Run обрабатывает очередь, пока не отменён ctx.
func (w *Worker) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Error("notify worker", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// backoff — пауза перед следующей попыткой: 30 с, 1 мин, 2 мин, … до 30 мин.
func backoff(attempts int) time.Duration {
	d := 30 * time.Second << max(attempts-1, 0)
	return min(d, 30*time.Minute)
}

// RunOnce отправляет до 20 уведомлений, срок которых настал, и возвращает, сколько обработано.
func (w *Worker) RunOnce(ctx context.Context) (int, error) {
	n := 0
	for n < 20 {
		done, err := w.sendOne(ctx)
		if err != nil || !done {
			return n, err
		}
		n++
	}
	return n, nil
}

// sendOne отправляет одно уведомление в своей транзакции: результат отправки фиксируется
// сразу, а FOR UPDATE SKIP LOCKED не даёт двум экземплярам API отправить его дважды.
func (w *Worker) sendOne(ctx context.Context) (bool, error) {
	tx, err := w.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var (
		id        int64
		recipient string
		text      string
		attempts  int
	)
	err = tx.QueryRow(ctx, `
		SELECT id, recipient, text, attempts FROM notifications
		WHERE state = 'queued' AND channel = 'whatsapp' AND next_attempt_at <= now()
		ORDER BY next_attempt_at, id
		LIMIT 1
		FOR UPDATE SKIP LOCKED`).Scan(&id, &recipient, &text, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	maxAttempts := w.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	extID, sendErr := w.Sender.Send(sendCtx, recipient, text, fmt.Sprintf("tms-notification-%d", id))
	cancel()

	switch {
	case sendErr == nil:
		_, err = tx.Exec(ctx, `UPDATE notifications SET state = 'sent', attempts = attempts + 1,
			external_id = $2, last_error = '', sent_at = now() WHERE id = $1`, id, extID)
	case errors.Is(sendErr, ErrNotConfigured):
		_, err = tx.Exec(ctx, `UPDATE notifications SET state = 'skipped',
			last_error = 'ChatApp не настроен' WHERE id = $1`, id)
	default:
		attempts++
		state := "queued"
		if attempts >= maxAttempts {
			state = "failed"
		}
		slog.Warn("whatsapp notification failed", "id", id, "attempt", attempts, "err", sendErr)
		_, err = tx.Exec(ctx, `UPDATE notifications SET state = $2, attempts = $3, last_error = $4,
			next_attempt_at = now() + make_interval(secs => $5) WHERE id = $1`,
			id, state, attempts, truncate(sendErr.Error(), 500), backoff(attempts).Seconds())
	}
	if err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
