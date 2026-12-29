# TMS — адресная доставка по городу

Сервис доставки от подачи заявки до вручения получателю: диспетчерская, мобильная
веб-версия (PWA) для курьера и страница отслеживания для получателя.
ТЗ и этапы — в [docs/TZ.md](docs/TZ.md).

## Что нужно

- Go 1.27+
- Node.js 24+
- Docker с Docker Compose

## Запуск

1. База данных (PostgreSQL 17 на `localhost:5433`):

   ```sh
   docker compose up -d --wait
   ```

2. Backend (API на `http://localhost:8080`, миграции применяются при старте):

   ```sh
   cd backend
   go run ./cmd/api
   ```

3. Frontend (`http://localhost:5173`):

   ```sh
   cd frontend
   npm install
   npm run dev
   ```

Проверка API:

```sh
curl http://localhost:8080/health
# {"db":"ok","status":"ok"}
```

Если база недоступна, `/health` возвращает `503` и `{"db":"unavailable","status":"degraded"}`.

## Разделы frontend

| Адрес | Для кого |
|---|---|
| `/dispatcher` | диспетчер |
| `/courier` | курьер (с телефона) |
| `/track/:код` | получатель |

## Настройки

| Переменная | По умолчанию |
|---|---|
| `HTTP_ADDR` | `:8080` |
| `DATABASE_URL` | `postgres://tms:tms@localhost:5433/tms?sslmode=disable` |
| `POSTGRES_PORT` (compose) | `5433` |
| `VITE_API_PROXY` (frontend) | `http://localhost:8080` |

## Остановка

```sh
docker compose down        # контейнер удаляется, данные остаются в томе pgdata
docker compose down -v     # вместе с данными
```
