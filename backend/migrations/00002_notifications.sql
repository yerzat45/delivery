-- +goose Up
-- Уведомления получателю. Пишутся в той же транзакции, что и смена статуса;
-- канал web показывается на странице /track/:код, whatsapp отправляет фоновый воркер через ChatApp.
CREATE TABLE notifications (
    id               BIGSERIAL PRIMARY KEY,
    order_id         BIGINT      NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    channel          TEXT        NOT NULL CHECK (channel IN ('web', 'whatsapp')),
    -- статус заявки, о котором уведомление
    event            TEXT        NOT NULL
        CHECK (event IN ('created', 'assigned', 'picked_up', 'in_transit', 'delivered', 'failed', 'cancelled')),
    recipient        TEXT        NOT NULL DEFAULT '',
    text             TEXT        NOT NULL,
    -- queued — ждёт отправки, sent — отправлено (для web — сразу), failed — попытки кончились,
    -- skipped — канал не настроен
    state            TEXT        NOT NULL CHECK (state IN ('queued', 'sent', 'failed', 'skipped')),
    attempts         INT         NOT NULL DEFAULT 0,
    last_error       TEXT        NOT NULL DEFAULT '',
    external_id      TEXT        NOT NULL DEFAULT '',
    next_attempt_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at          TIMESTAMPTZ
);

CREATE INDEX notifications_order_id_idx ON notifications (order_id, created_at);
CREATE INDEX notifications_queue_idx ON notifications (next_attempt_at) WHERE state = 'queued';

-- +goose Down
DROP TABLE notifications;
