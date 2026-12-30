-- +goose Up
-- Клиенты сами регистрируются (логин — телефон) и оформляют заказы; заказ помнит, кто его оформил.
ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('dispatcher', 'courier', 'client'));

ALTER TABLE orders ADD COLUMN client_id BIGINT REFERENCES users (id) ON DELETE SET NULL;
CREATE INDEX orders_client_id_idx ON orders (client_id, created_at DESC);
-- Свободные заказы для курьеров: созданные и ни на кого не назначенные.
CREATE INDEX orders_available_idx ON orders (created_at) WHERE status = 'created' AND courier_id IS NULL;

-- +goose Down
DROP INDEX orders_available_idx;
ALTER TABLE orders DROP COLUMN client_id;
DELETE FROM users WHERE role = 'client';
ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('dispatcher', 'courier'));
