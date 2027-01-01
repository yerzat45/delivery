# TMS — адресная доставка по городу

Сервис доставки от подачи заявки до вручения получателю: кабинет клиента, диспетчерская, мобильная
веб-версия (PWA) для курьера и страница отслеживания для получателя.

- Работающий сервис: https://yerzat-delivery.duckdns.org
- Требования, роли и сценарии: [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md); исходное ТЗ и этапы — [docs/TZ.md](docs/TZ.md)
- Как шла работа: [docs/HOW_WE_WORKED.md](docs/HOW_WE_WORKED.md)
- Деплой на сервер: [docs/DEPLOY.md](docs/DEPLOY.md); скриншоты — [docs/screenshots](docs/screenshots)

## Запуск на чистой машине

Нужен только Docker с Docker Compose (v2) и git. Go и Node.js не нужны: всё собирается в образе.

```sh
git clone https://github.com/yerzat45/delivery.git
cd delivery
cp .env.example .env        # заполните ADMIN_PASSWORD, DEMO_PASSWORD и ключи 2GIS
docker compose --profile app up -d --build --wait
docker compose exec app /app/api demo-seed     # демо-учётки и заказы, см. ниже
```

Сервис — на `http://localhost:8080` (порт меняется через `APP_PORT`), вход — `/login`.
Без ключей 2GIS (`DGIS_API_KEY`, `DGIS_MAPGL_KEY`) всё открывается, но нет карты и нельзя оформить новый заказ:
адреса проверяются Геокодером. Демо-заказы создаются и без ключа — с заранее заданными координатами Алматы.
Без `CHATAPP_*` уведомления видны только на сайте. Остановить: `docker compose --profile app down`
(с `-v` — вместе с данными).

На Windows в Git Bash команду с `/app/api` запускайте как `MSYS_NO_PATHCONV=1 docker compose exec app /app/api demo-seed`,
иначе Git Bash подменит путь.

## Тестовые данные и учётные записи

`demo-seed` создаёт (один раз; повторный запуск ничего не меняет) пользователей с общим паролем из `DEMO_PASSWORD`
(или `-password '…'`, от 8 символов) и 7 заказов по Алматы в разных статусах:

| Роль | Логин | Раздел |
|---|---|---|
| Диспетчер | `demo-dispatcher` | `/dispatcher` |
| Курьер | `demo-courier` или телефон `+7 700 000 01 01` (Ерлан Сапаров) | `/courier` |
| Курьер | `demo-courier2` или `+7 700 000 01 02` (Динара Касымова) | `/courier` |
| Клиент | телефон `+7 700 000 02 01` (Айгерим Нурланова) | `/client` |
| Получатель | без входа: код отслеживания из заказа | `/track/:код` |

Заказы: два свободных (`created`, один из них — клиента), взятый, забранный, в пути, вручённый (клиента) и
не доставленный с причиной. Получатели — выдуманные номера `+7 700 000 03 0x`
(или один свой номер: `demo-seed -recipient '+7…'`, чтобы видеть WhatsApp); WhatsApp для демо-заказов помечается
«пропущено», но новые смены статуса у них отправят сообщения, если ChatApp настроен.
Диспетчер из `ADMIN_LOGIN`/`ADMIN_PASSWORD` создаётся при запуске и от демо-данных не зависит.
Клиента можно завести и самому — «Регистрация» на `/login`.

## Разработка

Нужно:

- Go 1.27+
- Node.js 24+
- Docker с Docker Compose

На Windows всё сразу — одной командой из корня репозитория:

```sh
npm run dev
```

Скрипт `dev.ps1` поднимает базу (и Docker Desktop, если он не запущен), берёт переменные из
`deploy/.env.local` (ключи 2GIS, `ADMIN_LOGIN`/`ADMIN_PASSWORD` и др., см. `deploy/.env.example`;
в git не попадает), запускает API и frontend и печатает адреса: `http://localhost:5173` на ПК и
`http://<IP-в-сети>:5173` для телефона в той же Wi-Fi. Ctrl+C останавливает API и frontend, база остаётся.

Вручную, по шагам:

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

## Вход и роли

Три роли: **клиент** (раздел `/client`), **диспетчер** (`/dispatcher`) и **курьер** (`/courier`);
получатель ничего не вводит и смотрит доставку по коду на `/track/:код`. Вход — на `/login`, API выдаёт JWT (HS256, срок `JWT_TTL`), frontend хранит его в `localStorage` и шлёт в `Authorization: Bearer`.

- Первый диспетчер создаётся при запуске из `ADMIN_LOGIN` и `ADMIN_PASSWORD`, если такого логина ещё нет:

  ```sh
  cd backend
  ADMIN_LOGIN=admin ADMIN_PASSWORD='пароль-от-8-символов' go run ./cmd/api
  ```

- Клиент регистрируется сам (`/register`): имя, телефон (он же логин) и пароль; SMS-подтверждения нет.
- Курьеру пароль задаёт диспетчер в разделе «Курьеры» (колонка «Пароль»), там же — логин.
  Курьер входит по логину или по телефону в любом виде (`8 700 123 45 67`, `+7 (700) 123-45-67`). Логин уникален:
  3–32 символа, латинские буквы, цифры, `.`, `_`, `-`, первая — буква; регистр не важен.
- Каждый запрос заново проверяет пользователя в базе: отключённый курьер теряет доступ сразу, а не по истечении токена.
- После 5 неудачных попыток для пары «адрес + логин» (или 30 с одного адреса) вход закрывается на 15 минут (`429`).
- Без `JWT_SECRET` ключ генерируется при каждом запуске: удобно для разработки, но после перезапуска все выходят.

## API

Доступ: без входа — только `/health`, `POST /api/auth/login`, `POST /api/auth/register`, `/api/config` и `/api/track/{код}`;
`/api/courier/...` — роль курьера, `/api/client/...` — роль клиента, `/api/geocode` — диспетчер и клиент;
остальное — роль диспетчера. Без токена — `401`, с чужой ролью — `403`.

| Метод | Путь | Что делает |
|---|---|---|
| `POST` | `/api/auth/login` | вход: `{"login", "password"}` → `{"token", "expires_at", "user"}` |
| `POST` | `/api/auth/register` | регистрация клиента: `{"full_name", "phone", "password"}` → как у входа |
| `GET` | `/api/auth/me` | текущий пользователь |
| `GET` | `/api/orders?status=&active=true&courier_id=&client_id=&limit=` | список заявок, новые первыми (`active=true` — только незакрытые; `limit` 1–500, по умолчанию 100) |
| `POST` | `/api/orders` | создать заявку; оба адреса проверяются Геокодером 2GIS |
| `GET` | `/api/orders/{id}` | одна заявка (с `courier_name` и `next_statuses` — допустимыми переходами) |
| `PUT` | `/api/orders/{id}` | изменить данные заявки (все поля, как при создании); изменённые адреса проверяются заново |
| `POST` | `/api/orders/{id}/status` | сменить статус: `{"status", "courier_id"?, "comment"?}` |
| `GET` | `/api/orders/{id}/history` | история статусов |
| `GET` | `/api/couriers?active=true` | курьеры (с числом заявок в работе) |
| `POST` | `/api/couriers` | добавить курьера: `{"full_name", "phone", "login"}` |
| `PATCH` | `/api/couriers/{id}` | изменить курьера: `full_name`, `phone`, `login`, `is_active` |
| `PUT` | `/api/couriers/{id}/password` | задать курьеру пароль для входа: `{"password"}` (от 8 символов) |
| `GET` | `/api/couriers/locations` | свежие (до 15 минут) точки курьеров для карты |
| `GET` | `/api/clients` | клиенты: имя, телефон, дата регистрации, число заказов и дата последнего |
| `GET` | `/api/config` | публично: ключ 2GIS MapGL и центр карты для frontend |
| `GET` | `/api/orders/{id}/notifications` | журнал уведомлений получателю (сайт и WhatsApp, со статусом отправки) |
| `GET` | `/api/track/{код}` | публично: статус доставки для получателя (без телефонов и данных отправителя); пока заказ в пути — `courier`: где курьер и сколько осталось |
| `GET` | `/api/courier` | вошедший курьер (мобильная часть) |
| `GET` | `/api/courier/orders?closed=true` | его заявки: незакрытые или 30 последних закрытых |
| `GET` | `/api/courier/orders/available` | свободные заказы (`created` без курьера), без телефонов |
| `POST` | `/api/courier/orders/{id}/take` | взять свободный заказ; если его уже взял другой — `409` |
| `POST` | `/api/courier/orders/{id}/status` | курьер меняет статус своей заявки: `{"status", "comment"}` |
| `POST` | `/api/courier/location` | геопозиция курьера `{"lat", "lon", "accuracy"?}`; `{"tracking": false}` — заказа в пути нет, точка не сохранена |
| `GET` | `/api/client/orders` | заказы клиента |
| `POST` | `/api/client/orders` | клиент оформляет заказ (тело как у `POST /api/orders`) |
| `GET` | `/api/client/orders/{id}/history` | история статусов своего заказа |
| `GET` | `/api/client/orders/{id}/tracking` | где курьер и сколько осталось, пока заказ забран или в пути (иначе `{"courier": null}`) |
| `POST` | `/api/client/orders/{id}/status` | отменить свой заказ, пока его не взял курьер: `{"status": "cancelled"}` |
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

Сам курьер (маршруты `/api/courier/...`) может только: взять свободный заказ (`created → assigned`), `assigned → picked_up`, `picked_up → in_transit | failed`,
`in_transit → delivered | failed`; для `failed` нужна причина в `comment`. Чужая заявка для курьера — `404`.
Курьер определяется по токену.

Недопустимый переход и изменение закрытой заявки (`delivered`, `failed`, `cancelled`) — `409`.
Отключить курьера с незакрытыми заявками нельзя (`409`), назначить отключённого — тоже (`422`).

Тесты: `cd backend && go test ./...`; тесты с базой запускаются, если задан `TEST_DATABASE_URL`
(лучше отдельная база, например `postgres://tms:tms@localhost:5433/tms_test?sslmode=disable`).

## Разделы frontend

| Адрес | Для кого |
|---|---|
| `/login`, `/register` | вход для всех ролей, регистрация клиента |
| `/client` | клиент: свои заказы, где курьер и сколько осталось, новый заказ, отмена до взятия курьером |
| `/dispatcher` | диспетчер: карта, заявки, назначение курьеров |
| `/dispatcher/couriers` | диспетчер: курьеры |
| `/dispatcher/clients` | диспетчер: клиенты и их заказы |
| `/courier` | курьер с телефона (PWA): свободные заказы, свои заявки, передача геопозиции, звонок, маршрут в 2GIS, смена статуса |
| `/track`, `/track/:код` | получатель: статус доставки по коду и уведомления |

## Уведомления получателю

При создании заявки и каждой смене статуса в той же транзакции пишутся уведомления (таблица `notifications`):

- **на сайте** — все события, их видно на странице `/track/:код`;
- **WhatsApp через ChatApp** — только «создана» (с кодом и ссылкой), «в пути», «вручена», «не доставлена», «отменена».
  Их отправляет фоновый воркер в процессе API: каждые 5 секунд, до 5 попыток с паузой от 30 секунд до 30 минут.
  Без настроек ChatApp сообщения помечаются «пропущено». Журнал и статус отправки видны диспетчеру в панели заявки.

Ссылка в сообщениях строится из `PUBLIC_URL`; без него в сообщении только код отслеживания.

## Где курьер

Пока у курьера есть забранный заказ или заказ в пути, страница `/courier` берёт геопозицию из браузера
(спрашивает разрешение; нужен HTTPS или `localhost`) и шлёт её раз в 20–30 секунд. Хранится только последняя точка
(`courier_locations`); после вручения или недоставки последнего заказа она удаляется, а точка старше 15 минут
нигде не показывается.

- **Клиент** видит курьера своего заказа с момента «забран»: расстояние, время и карту («Где курьер»).
- **Получатель** на `/track/:код` — только пока заказ «в пути»: раньше точка курьера выдавала бы адрес отправителя.
- **Диспетчер** видит всех таких курьеров на своей карте (метки «К»).

Расстояние до адреса вручения — по дорогам и со временем в пути через Routing API 2GIS (тот же `DGIS_API_KEY`).
Маршрут строится заново только на новую точку курьера. Если 2GIS недоступен или ключа нет — по прямой, с пометкой.

## PWA курьера

Манифест — `frontend/public/manifest.webmanifest` (старт с `/courier`), service worker — `frontend/public/sw.js`.
Service worker регистрируется только в сборке (`npm run build`, проверка — `npm run preview`), в `npm run dev` его нет.
Он хранит оболочку приложения и файлы сборки для запуска без сети; запросы `/api` не кэшируются.
Установка на телефон требует HTTPS (кроме `localhost`). После изменения `sw.js` поднимите версию `CACHE` в нём.

Курьер входит по телефону или логину и паролю от диспетчера; вход сохраняется в браузере телефона до выхода или конца срока токена.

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
| `DGIS_ROUTING_URL` | `https://routing.api.2gis.com/routing/7.0.0/global` (расстояние до вручения по дорогам) |
| `DGIS_MAPGL_KEY` | — (ключ 2GIS MapGL для карты диспетчера; передаётся в браузер, без него карта не показывается) |
| `PUBLIC_URL` | — (адрес сервиса для ссылки отслеживания в уведомлениях, например `https://tms.example.com`) |
| `CHATAPP_EMAIL`, `CHATAPP_PASSWORD`, `CHATAPP_APP_ID` | — (вход в API ChatApp; без них WhatsApp не отправляется) |
| `CHATAPP_LICENSE_ID` | — (лицензия ChatApp, к которой подключён номер WhatsApp) |
| `CHATAPP_MESSENGER` | `grWhatsApp` (тип мессенджера в ChatApp: `grWhatsApp`, `caWhatsApp` или `WhatsApp`) |
| `CHATAPP_URL` | `https://api.chatapp.online` |
| `MAP_CENTER` | — (центр карты `долгота,широта`; если не задан, ищется центр `GEOCODER_CITY`) |
| `JWT_SECRET` | — (ключ подписи токенов, от 32 символов; без него — случайный при каждом запуске) |
| `JWT_TTL` | `12h` (срок входа) |
| `ADMIN_LOGIN`, `ADMIN_PASSWORD` | — (первый диспетчер, создаётся при запуске, если логина ещё нет) |
| `TRUST_PROXY` | `false` (брать адрес клиента из `X-Forwarded-For`; включайте только за своим прокси) |
| `STATIC_DIR` | — (папка собранного frontend; если задана, API сам отдаёт SPA) |
| `DEMO_PASSWORD` | — (пароль демо-учёток для `api demo-seed`; можно передать и флагом `-password`) |
| `APP_PORT` (compose, профиль `app`) | `8080` |

## Деплой

Docker-образ (`Dockerfile` в корне: сборка frontend и API, один бинарник отдаёт и API, и SPA) и набор для сервера
в `deploy/` (PostgreSQL, приложение, Caddy с HTTPS). Порядок — в [docs/DEPLOY.md](docs/DEPLOY.md).
CI (`.github/workflows/ci.yml`): gofmt, vet, тесты с PostgreSQL, сборка frontend и образа.

## Остановка

```sh
docker compose down        # контейнер удаляется, данные остаются в томе pgdata
docker compose down -v     # вместе с данными
```
