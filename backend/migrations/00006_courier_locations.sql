-- +goose Up
-- Последняя геопозиция курьера: мобильная часть присылает её, пока у курьера есть забранный заказ или заказ в пути.
-- Хранится только одна точка на курьера; клиенту и получателю она видна лишь для их заказа в работе.
CREATE TABLE courier_locations (
    courier_id  BIGINT           PRIMARY KEY REFERENCES couriers (id) ON DELETE CASCADE,
    lat         DOUBLE PRECISION NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lon         DOUBLE PRECISION NOT NULL CHECK (lon BETWEEN -180 AND 180),
    accuracy    DOUBLE PRECISION CHECK (accuracy >= 0),
    recorded_at TIMESTAMPTZ      NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE courier_locations;
