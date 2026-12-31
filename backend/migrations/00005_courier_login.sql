-- +goose Up
-- Логин курьера в дополнение к телефону: войти можно и по нему, и по номеру (users.login остаётся телефоном).
-- Логин начинается с латинской буквы, поэтому с номером не путается. NULL — курьер заведён до этой миграции,
-- он входит по телефону, пока диспетчер не задаст логин.
ALTER TABLE couriers ADD COLUMN login TEXT
    CONSTRAINT couriers_login_key UNIQUE
    CONSTRAINT couriers_login_check CHECK (login ~ '^[a-z][a-z0-9._-]{2,31}$');

-- +goose Down
ALTER TABLE couriers DROP COLUMN login;
