# CLAUDE.md

TMS — сервис адресной доставки по городу: от подачи заявки до вручения получателю.
Полное ТЗ и этапы MVP — в [docs/TZ.md](docs/TZ.md).

## Стек

- **Backend**: Go, роутер chi, PostgreSQL через pgx (pgxpool), миграции goose, вход по JWT (golang-jwt, bcrypt).
- **Frontend**: Vite + React + TypeScript, React Router, TanStack Query.
- **Карты**: 2GIS MapGL и Геокодер (этап 3).
- **Уведомления**: в сервисе и в WhatsApp через ChatApp (этап 5).
- Курьер работает через мобильную веб-версию (PWA); отдельного приложения нет.

## Структура

```
backend/
  cmd/api/            точка входа HTTP API (main.go); подкоманды healthcheck и demo-seed (демо-учётки и заказы)
  cmd/chatapp-check/  проверка настроек ChatApp: лицензии и мессенджеры, тестовое сообщение (-to +7...)
  internal/config/    настройки из переменных окружения
  internal/db/        пул pgx и запуск миграций goose
  internal/geocode/   клиент Геокодера 2GIS
  internal/orders/    заявки: хранилище (pgx) и допустимые переходы статусов
  internal/couriers/  курьеры (pgx)
  internal/auth/      пользователи и роли, пароли (bcrypt), JWT, middleware, ограничение попыток входа
  internal/demo/      демо-данные для показа (demo.Seed): учётки всех ролей и 7 заказов, WhatsApp у них skipped
  internal/routing/   расстояние до вручения: Routing API 2GIS с кэшем, без него — по прямой
  internal/notify/    уведомления получателю: тексты, очередь, воркер, клиент ChatApp (WhatsApp)
  internal/httpapi/   роутер chi и обработчики, отдача SPA (static.go); testenv_test.go — общий тестовый env с токеном
  migrations/         SQL-миграции goose (встраиваются в бинарник через embed)
frontend/
  src/router.tsx      маршруты: /, /login, /register, /dispatcher, /dispatcher/couriers, /dispatcher/clients, /courier, /client, /track/:code
  src/auth.ts         сессия (JWT в localStorage), RequireRole.tsx — защита разделов по роли
  src/pages/          страницы разделов (dispatcher/ — карта MapGL, форма, панель заявки, курьеры, клиенты;
                      CourierPage + courier/ — мобильная часть курьера; ClientPage — заказы клиента,
                      RegisterPage — регистрация клиента)
  src/api.ts          запросы к API
  public/             манифест PWA, sw.js (service worker), иконки
docs/TZ.md            техническое задание и этапы
docs/REQUIREMENTS.md  роли, сценарии, решения, что не вошло; HOW_WE_WORKED.md — как шла работа (с ИИ)
docs/DEPLOY.md        деплой на сервер; docs/SUBMISSION.md — что сдаётся и где; docs/screenshots/ — скриншоты
Dockerfile            образ: frontend + API в одном бинарнике (distroless)
deploy/               docker-compose для сервера (postgres, app, Caddy с HTTPS), .env.example;
                      server-setup.sh — настройка VPS, update.sh — автодеплой (вызывает CI по deploy-ключу)
.github/workflows/    CI: gofmt, vet, тесты с PostgreSQL, сборка frontend; на push в main — образ в GHCR и деплой
docker-compose.yml    PostgreSQL для локальной разработки; профиль app — весь сервис в Docker (.env из .env.example в корне)
dev.ps1, package.json `npm run dev` в корне: всё для локальной разработки одной командой (Windows)
```

## Запуск

`npm run dev` в корне (Windows) — `dev.ps1`: база, переменные из `deploy/.env.local` (не выводить его содержимое),
API на 127.0.0.1:8080 и Vite с `--host` на :5173; Ctrl+C останавливает оба. Вручную:

```sh
docker compose up -d --wait          # PostgreSQL на localhost:5433
cd backend && go run ./cmd/api       # API на :8080, миграции применяются при старте
cd frontend && npm install && npm run dev   # http://localhost:5173
```

Переменные backend: `HTTP_ADDR` (по умолчанию `:8080`),
`DATABASE_URL` (по умолчанию `postgres://tms:tms@localhost:5433/tms?sslmode=disable`).
Геокодер 2GIS: `DGIS_API_KEY` (без него `/api/geocode` и `POST /api/orders` отвечают 503),
`GEOCODER_CITY` (город поиска), `DGIS_GEOCODER_URL` (переопределение адреса метода).
Карта: `DGIS_MAPGL_KEY` (отдаётся в браузер через `/api/config`), `MAP_CENTER` (`долгота,широта`).
Уведомления: `PUBLIC_URL` (ссылка `/track/:код`), `CHATAPP_EMAIL`, `CHATAPP_PASSWORD`, `CHATAPP_APP_ID`,
`CHATAPP_LICENSE_ID`, `CHATAPP_MESSENGER`; без ChatApp WhatsApp-уведомления помечаются `skipped`.
Вход: `JWT_SECRET` (от 32 символов; без него случайный при запуске), `JWT_TTL` (12h), `ADMIN_LOGIN`/`ADMIN_PASSWORD`
(первый диспетчер, создаётся при запуске), `TRUST_PROXY`, `STATIC_DIR` (папка собранного frontend).
Порт Postgres в compose меняется через `POSTGRES_PORT`; тогда поменяйте и `DATABASE_URL`.

Vite проксирует `/api` и `/health` на `http://localhost:8080` (переопределяется `VITE_API_PROXY`).

## Проверки

```sh
cd backend && go build ./... && go vet ./... && go test ./...   # TEST_DATABASE_URL включает тест API с БД
cd frontend && npm run build          # tsc + vite build
```

## Соглашения

- Все маршруты API — под `/api/...`; `/health` есть и в корне, и как `/api/health`.
- Статусы заявки в БД хранятся кодами: `created`, `assigned`, `picked_up`, `in_transit`,
  `delivered`, `failed`, `cancelled` (соответствие русским названиям — в docs/TZ.md).
- Каждая смена статуса пишется в `order_status_history`; статус меняется только через
  `orders.Store.ChangeStatus`, допустимые переходы — в `transitions` (`backend/internal/orders`).
  Курьеру доступны только `courierTransitions` (через `StatusChange.AsCourier`), клиенту — `clientTransitions`.
- Роли: `dispatcher`, `courier` и `client` (таблица `users`, у курьера `courier_id`). Клиент регистрируется сам
  (`POST /api/auth/register`, логин — телефон, без SMS), оформляет заказы (`orders.client_id`) и видит только свои. Диспетчер видит список клиентов
  (`GET /api/clients`, `auth.Service.Clients`) и заказы клиента (`GET /api/orders?client_id=`).
  В роутере группы: публичная (`/health`, `POST /api/auth/login`, `POST /api/auth/register`, `/api/config`, `/api/track/{код}`),
  диспетчер, курьер (`/api/courier/...`), клиент (`/api/client/...`); `/api/geocode` — диспетчеру и клиенту.
  Курьер и клиент — из токена `auth.FromContext`, не из пути. Новый маршрут кладите в группу нужной роли;
  `Deps.Auth` обязателен.
- Курьер сам берёт свободный заказ (`created` без курьера): `POST /api/courier/orders/{id}/take` →
  `ChangeStatus` с `AsCourier` и статусом `assigned` под блокировкой строки; занятый — `ErrAlreadyTaken` (409).
  В списке свободных телефоны скрыты. Клиент может только отменить свой заказ до взятия (`clientTransitions`, `AsClient`).
- Токен проверяется по базе на каждый запрос (отключённый курьер теряет доступ сразу). Курьер входит по телефону
  (`users.login`, `couriers.Update` держит его в синхроне) или по логину (`couriers.login`, задаёт диспетчер;
  первая — латинская буква, чтобы не путать с номером; у старых курьеров может быть NULL).
- Тесты API с БД получают роутер и токен диспетчера через `newTestEnv` (`testenv_test.go`).
- Уведомления пишутся хуком `orders.Store.OnStatus` (`notify.Notifier.Enqueue`) в транзакции смены статуса;
  WhatsApp отправляет `notify.Worker`, по одному сообщению на транзакцию. `/api/track/{код}` публичный —
  не отдавайте в нём телефоны и данные отправителя.
- Геопозиция курьера (`courier_locations`, одна точка на курьера) хранится, только пока у него есть заказ
  `picked_up`/`in_transit` (`couriers.SaveLocation`), и удаляется после последней доставки. Показ — `liveAPI.forOrder`:
  клиенту с `picked_up`, получателю на `/api/track` — только `in_transit` (раньше точка выдала бы адрес отправителя);
  точка старше `couriers.LocationMaxAge` не показывается. Расстояние — `routing.Estimator` (2GIS, иначе по прямой).
- Запросы `/api` service worker не кэширует; меняя `frontend/public/sw.js`, поднимайте версию `CACHE`.
- Новая миграция — новый файл `backend/migrations/NNNNN_описание.sql` с секциями
  `-- +goose Up` / `-- +goose Down`. Уже применённые миграции не редактировать.
- Тексты интерфейса — на русском.
- Поля телефона — только `PhoneInput` (маска +7 747 669 8715, `frontend/src/phone.ts`); показ сохранённого
  номера — `displayPhone`. Сервер сам приводит номер к +77476698715.
- Вёрстка должна помещаться в 320–375px без горизонтальной прокрутки; таблицы с классом `cards`
  на узком экране становятся карточками, подписи ячеек — в `data-label`.
