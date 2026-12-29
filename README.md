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

## API

| Метод | Путь | Что делает |
|---|---|---|
| `GET` | `/api/orders?status=&active=true&courier_id=&limit=` | список заявок, новые первыми (`active=true` — только незакрытые; `limit` 1–500, по умолчанию 100) |
| `POST` | `/api/orders` | создать заявку; оба адреса проверяются Геокодером 2GIS |
| `GET` | `/api/orders/{id}` | одна заявка (с `courier_name` и `next_statuses` — допустимыми переходами) |
| `PUT` | `/api/orders/{id}` | изменить данные заявки (все поля, как при создании); изменённые адреса проверяются заново |
| `POST` | `/api/orders/{id}/status` | сменить статус: `{"status", "courier_id"?, "comment"?}` |
| `GET` | `/api/orders/{id}/history` | история статусов |
| `GET` | `/api/couriers?active=true` | курьеры (с числом заявок в работе) |
| `POST` | `/api/couriers` | добавить курьера: `{"full_name", "phone"}` |
| `PATCH` | `/api/couriers/{id}` | изменить курьера: `full_name`, `phone`, `is_active` |
| `GET` | `/api/config` | ключ 2GIS MapGL и центр карты для frontend |
| `GET` | `/api/orders/{id}/notifications` | журнал уведомлений получателю (сайт и WhatsApp, со статусом отправки) |
| `GET` | `/api/track/{код}` | публично: статус доставки для получателя (без телефонов и данных отправителя) |
| `GET` | `/api/courier/{courierId}` | курьер (мобильная часть) |
| `GET` | `/api/courier/{courierId}/orders?closed=true` | заявки курьера: незакрытые или 30 последних закрытых |
| `POST` | `/api/courier/{courierId}/orders/{id}/status` | курьер меняет статус своей заявки: `{"status", "comment"}` |
| `GET` | `/api/geocode?q=` | проверить адрес в 2GIS (до 5 вариантов) |

Тело `POST /api/orders`: `sender_name`, `sender_phone`, `pickup_address`, `recipient_name`,
`recipient_phone`, `delivery_address`, `comment` (необязательно). Телефоны приводятся к виду `+77001234567`
(номер на `8` из 11 цифр считается `+7`). Ошибки — `{"error": "...", "fields": {"поле": "текст"}}`,
код `422`, если поле не заполнено или адрес не найден.

Переходы статусов:

| Из | Куда |
|---|---|
| `created` | `assigned` (нужен `courier_id`), `cancelled` |
| `assigned` | `assigned` (переназначить), `picked_up`, `created` (снять курьера), `cancelled` |
| `picked_up` | `in_transit`, `failed`, `cancelled` |
| `in_transit` | `delivered`, `failed` |

Сам курьер (маршруты `/api/courier/...`) может только: `assigned → picked_up`, `picked_up → in_transit | failed`,
`in_transit → delivered | failed`; для `failed` нужна причина в `comment`. Чужая заявка для курьера — `404`.
До этапа 6 курьер определяется по `courierId` в пути, потом — по JWT.

Недопустимый переход и изменение закрытой заявки (`delivered`, `failed`, `cancelled`) — `409`.
Отключить курьера с незакрытыми заявками нельзя (`409`), назначить отключённого — тоже (`422`).

Тесты: `cd backend && go test ./...`; тест API с базой запускается, если задан
`TEST_DATABASE_URL=postgres://tms:tms@localhost:5433/tms?sslmode=disable`.

## Разделы frontend

| Адрес | Для кого |
|---|---|
| `/dispatcher` | диспетчер: карта, заявки, назначение курьеров |
| `/dispatcher/couriers` | диспетчер: курьеры |
| `/courier` | курьер с телефона (PWA): свои заявки, звонок, маршрут в 2GIS, смена статуса |
| `/track`, `/track/:код` | получатель: статус доставки по коду и уведомления |

## Уведомления получателю

При создании заявки и каждой смене статуса в той же транзакции пишутся уведомления (таблица `notifications`):

- **на сайте** — все события, их видно на странице `/track/:код`;
- **WhatsApp через ChatApp** — только «создана» (с кодом и ссылкой), «в пути», «вручена», «не доставлена», «отменена».
  Их отправляет фоновый воркер в процессе API: каждые 5 секунд, до 5 попыток с паузой от 30 секунд до 30 минут.
  Без настроек ChatApp сообщения помечаются «пропущено». Журнал и статус отправки видны диспетчеру в панели заявки.

Ссылка в сообщениях строится из `PUBLIC_URL`; без него в сообщении только код отслеживания.

## PWA курьера

Манифест — `frontend/public/manifest.webmanifest` (старт с `/courier`), service worker — `frontend/public/sw.js`.
Service worker регистрируется только в сборке (`npm run build`, проверка — `npm run preview`), в `npm run dev` его нет.
Он хранит оболочку приложения и файлы сборки для запуска без сети; запросы `/api` не кэшируются.
Установка на телефон требует HTTPS (кроме `localhost`). После изменения `sw.js` поднимите версию `CACHE` в нём.

Пока нет входа (этап 6), курьер выбирает себя из списка, выбор хранится в браузере телефона.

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
| `DGIS_MAPGL_KEY` | — (ключ 2GIS MapGL для карты диспетчера; передаётся в браузер, без него карта не показывается) |
| `PUBLIC_URL` | — (адрес сервиса для ссылки отслеживания в уведомлениях, например `https://tms.example.com`) |
| `CHATAPP_EMAIL`, `CHATAPP_PASSWORD`, `CHATAPP_APP_ID` | — (вход в API ChatApp; без них WhatsApp не отправляется) |
| `CHATAPP_LICENSE_ID` | — (лицензия ChatApp, к которой подключён номер WhatsApp) |
| `CHATAPP_MESSENGER` | `grWhatsApp` (тип мессенджера в ChatApp: `grWhatsApp`, `caWhatsApp` или `WhatsApp`) |
| `CHATAPP_URL` | `https://api.chatapp.online` |
| `MAP_CENTER` | — (центр карты `долгота,широта`; если не задан, ищется центр `GEOCODER_CITY`) |

## Остановка

```sh
docker compose down        # контейнер удаляется, данные остаются в томе pgdata
docker compose down -v     # вместе с данными
```
