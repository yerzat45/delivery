-- +goose Up
-- Учётные записи для входа. Роль dispatcher — диспетчерская, courier — мобильная часть курьера.
-- Логин курьера — его телефон; учётная запись курьера связана с couriers.
CREATE TABLE users (
    id             BIGSERIAL PRIMARY KEY,
    login          TEXT        NOT NULL UNIQUE,
    password_hash  TEXT        NOT NULL,
    role           TEXT        NOT NULL CHECK (role IN ('dispatcher', 'courier')),
    full_name      TEXT        NOT NULL DEFAULT '',
    courier_id     BIGINT      UNIQUE REFERENCES couriers (id) ON DELETE CASCADE,
    is_active      BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((role = 'courier') = (courier_id IS NOT NULL))
);

-- +goose Down
DROP TABLE users;
