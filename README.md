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

## API заявок

| Метод | Путь | Что делает |
|---|---|---|
| `GET` | `/api/orders?status=&limit=` | список заявок, новые первыми (`limit` 1–500, по умолчанию 100) |
| `POST` | `/api/orders` | создать заявку; оба адреса проверяются Геокодером 2GIS |
| `GET` | `/api/orders/{id}` | одна заявка |
| `GET` | `/api/geocode?q=` | проверить адрес в 2GIS (до 5 вариантов) |

Тело `POST /api/orders`: `sender_name`, `sender_phone`, `pickup_address`, `recipient_name`,
`recipient_phone`, `delivery_address`, `comment` (необязательно). Телефоны приводятся к виду `+77001234567`
(номер на `8` из 11 цифр считается `+7`). Ошибки — `{"error": "...", "fields": {"поле": "текст"}}`,
код `422`, если поле не заполнено или адрес не найден.

Тесты: `cd backend && go test ./...`; тест API с базой запускается, если задан
`TEST_DATABASE_URL=postgres://tms:tms@localhost:5433/tms?sslmode=disable`.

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
| `DGIS_API_KEY` | — (ключ API 2GIS; без него проверка адресов и создание заявок отвечают `503`) |
| `GEOCODER_CITY` | — (город, в котором ищутся адреса, например `Астана`) |
| `DGIS_GEOCODER_URL` | `https://catalog.api.2gis.com/3.0/items/geocode` |

## Остановка

```sh
docker compose down        # контейнер удаляется, данные остаются в томе pgdata
docker compose down -v     # вместе с данными
```
