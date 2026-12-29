-- +goose Up
CREATE TABLE couriers (
    id          BIGSERIAL PRIMARY KEY,
    full_name   TEXT        NOT NULL,
    phone       TEXT        NOT NULL UNIQUE,
    is_active   BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE orders (
    id                BIGSERIAL PRIMARY KEY,
    -- публичный код для страницы /track/:код
    tracking_code     TEXT        NOT NULL UNIQUE,
    status            TEXT        NOT NULL DEFAULT 'created'
        CHECK (status IN ('created', 'assigned', 'picked_up', 'in_transit', 'delivered', 'failed', 'cancelled')),

    sender_name       TEXT        NOT NULL,
    sender_phone      TEXT        NOT NULL,
    pickup_address    TEXT        NOT NULL,
    pickup_lat        DOUBLE PRECISION,
    pickup_lon        DOUBLE PRECISION,

    recipient_name    TEXT        NOT NULL,
    recipient_phone   TEXT        NOT NULL,
    delivery_address  TEXT        NOT NULL,
    delivery_lat      DOUBLE PRECISION,
    delivery_lon      DOUBLE PRECISION,

    comment           TEXT        NOT NULL DEFAULT '',
    courier_id        BIGINT      REFERENCES couriers (id) ON DELETE SET NULL,

    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX orders_status_idx ON orders (status);
CREATE INDEX orders_courier_id_idx ON orders (courier_id);

CREATE TABLE order_status_history (
    id           BIGSERIAL PRIMARY KEY,
    order_id     BIGINT      NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    from_status  TEXT,
    to_status    TEXT        NOT NULL
        CHECK (to_status IN ('created', 'assigned', 'picked_up', 'in_transit', 'delivered', 'failed', 'cancelled')),
    courier_id   BIGINT      REFERENCES couriers (id) ON DELETE SET NULL,
    comment      TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX order_status_history_order_id_idx ON order_status_history (order_id, created_at);

-- +goose Down
DROP TABLE order_status_history;
DROP TABLE orders;
DROP TABLE couriers;
