# Деплой

Сервис собирается в один Docker-образ: бинарник Go отдаёт и API, и собранный frontend (SPA).
На сервере его запускает `deploy/docker-compose.yml` вместе с PostgreSQL и Caddy, который получает
сертификат Let's Encrypt и проксирует HTTPS на приложение.

```
Интернет ─▶ Caddy :80/:443 ─▶ app :8080 (API + SPA) ─▶ postgres :5432
```

Наружу открыты только порты 80 и 443 (и 22 для SSH). PostgreSQL и приложение доступны лишь внутри сети compose.

Образ собирает CI и публикует в `ghcr.io/yerzat45/delivery` (теги `latest` и sha коммита); на сервере
ничего не собирается — при 1–2 ГБ памяти сборка Go и frontend там тяжела. После успешного CI на push в `main`
задача `deploy` обновляет сервер сама (см. «Автодеплой»).

Рабочий сервер: `https://yerzat-delivery.duckdns.org`, VPS `109.248.31.104`, каталог `/opt/delivery`.

## Что нужно

- Linux-сервер с Docker и Docker Compose (v2), 1 ГБ памяти хватает.
- Домен, A-запись которого указывает на сервер. Порты 80 и 443 открыты: по ним Caddy получает сертификат.
- Ключи 2GIS (геокодер и MapGL), по желанию — доступ к ChatApp для WhatsApp.

## Первый запуск

На чистом Ubuntu 24.04 (от root) `deploy/server-setup.sh` ставит Docker, swap 2 ГБ, ufw (22, 80, 443),
создаёт пользователя `deploy` для автодеплоя и клонирует репозиторий в `/opt/delivery`:

```sh
bash server-setup.sh "$(cat delivery_deploy.pub)"   # публичная часть deploy-ключа
cd /opt/delivery/deploy
cp .env.example .env
chmod 600 .env
```

Заполните `.env`:

| Переменная | Что указать |
|---|---|
| `DOMAIN` | домен сервиса, например `tms.example.com` |
| `POSTGRES_PASSWORD` | `openssl rand -hex 24` |
| `JWT_SECRET` | `openssl rand -hex 32`; при смене все пользователи выйдут |
| `ADMIN_LOGIN`, `ADMIN_PASSWORD` | первый диспетчер, пароль от 8 символов |
| `DGIS_API_KEY`, `DGIS_MAPGL_KEY`, `GEOCODER_CITY` | ключи 2GIS и город поиска адресов |
| `CHATAPP_*` | вход в ChatApp; без них уведомления только на сайте |

`PUBLIC_URL` (ссылка в уведомлениях) compose задаёт сам: `https://$DOMAIN`.

Запуск (образ из GHCR; `--build` — собрать на месте, если образа ещё нет):

```sh
docker compose up -d
docker compose ps                  # app должен стать healthy
docker compose logs -f app         # миграции, «dispatcher account created»
```

Откройте `https://ДОМЕН/login` и войдите как диспетчер. Учётная запись создаётся один раз:
потом `ADMIN_PASSWORD` из `.env` можно убрать, на существующего пользователя он не влияет.
Курьерам пароли задаются в разделе «Курьеры».

### Демо-данные (по желанию)

Для показа сервиса можно один раз создать демо-учётки (диспетчер `demo-dispatcher`, курьеры `demo-courier` и
`demo-courier2`, клиент `+77000000201`) с общим паролем и 7 заказов по Алматы; список — в README, «Тестовые данные»:

```sh
docker compose exec app /app/api demo-seed -password 'отдельный-пароль-для-демо' -recipient '+7XXXXXXXXXX'
```

`-recipient` — необязательный: свой номер получателя у всех демо-заказов, чтобы WhatsApp при смене статусов
проверяющими приходил вам, а не на выдуманные номера.

Повторный запуск ничего не меняет. Не используйте пароль настоящего диспетчера. Получатели демо-заказов — выдуманные
номера `+7700000030x`: WhatsApp при их создании не отправляется, но новые смены статуса при настроенном ChatApp
отправят сообщения на эти номера. Демо-курьеров после показа можно отключить в разделе «Курьеры».

## Автодеплой

В CI (`.github/workflows/ci.yml`) после тестов задача `image` публикует образ, а задача `deploy` (только push в `main`)
заходит на сервер как `deploy` по отдельному ключу. В `/home/deploy/.ssh/authorized_keys` этот ключ привязан к
`deploy/update.sh` (`command=…,restrict`): ничего другого им выполнить нельзя. Скрипт получает sha коммита,
проверяет, что он из `main`, делает `git reset --hard` до него, пишет `APP_IMAGE` в `.env`, `docker compose pull`
и `up -d app` (и `caddy`, если он уже запущен: первый раз его запускают вручную, когда DNS указывает на сервер), ждёт `healthy`. Миграции применяются при старте приложения. `GITHUB_TOKEN` задачи передаётся на вход
скрипта для входа в GHCR и перестаёт действовать после задачи.

Секреты репозитория (Settings → Secrets and variables → Actions):

| Имя | Что |
|---|---|
| `DEPLOY_SSH_KEY` (secret) | приватная часть deploy-ключа целиком, с `-----BEGIN…`/`-----END…` |
| `DEPLOY_HOST` (secret) | адрес сервера, `109.248.31.104` |
| `DEPLOY_KNOWN_HOSTS` (secret) | вывод `ssh-keyscan -t ed25519 109.248.31.104` |
| `DEPLOY_URL` (variable) | `https://yerzat-delivery.duckdns.org`, для проверки `/health` после деплоя |

## Обновление вручную

```sh
sudo -u deploy /opt/delivery/deploy/update.sh <полный sha коммита из main>
```

Миграции применяются при старте приложения. Уже применённые миграции не меняются,
поэтому обновление не трогает данные; откат версии назад после новой миграции не поддерживается — сначала сделайте копию базы.

## Резервные копии

Копия базы:

```sh
docker compose exec -T postgres pg_dump -U tms -Fc tms > tms-$(date +%F).dump
```

Ежедневно через cron (храните копии и вне сервера):

```
15 3 * * * cd /path/to/delivery/deploy && docker compose exec -T postgres pg_dump -U tms -Fc tms > /backup/tms-$(date +\%F).dump
```

Восстановление в пустую базу:

```sh
docker compose stop app
docker compose exec -T postgres pg_restore -U tms -d tms --clean --if-exists < tms-2026-01-01.dump
docker compose start app
```

Данные PostgreSQL лежат в томе `pgdata`, сертификаты Caddy — в `caddy_data`. `docker compose down` их не удаляет,
`docker compose down -v` — удаляет.

## Безопасность

- `.env` не попадает в git (`.gitignore`); держите его с правами `600`.
- Приложение работает в образе distroless от непривилегированного пользователя.
- `TRUST_PROXY=true` задан в compose, потому что перед приложением стоит Caddy: адрес клиента берётся из
  `X-Forwarded-For` для ограничения попыток входа. Не публикуйте порт приложения наружу в обход Caddy.
- Ключ `DGIS_MAPGL_KEY` виден в браузере — ограничьте его в кабинете 2GIS своим доменом.
- Курьер, отключённый в разделе «Курьеры», теряет доступ сразу.

## Без compose

Образ можно запускать и отдельно, со своей базой PostgreSQL и своим прокси с HTTPS:

```sh
docker build -t tms .
docker run -d -p 127.0.0.1:8080:8080 \
  -e DATABASE_URL='postgres://…' -e JWT_SECRET=… -e ADMIN_LOGIN=admin -e ADMIN_PASSWORD=… \
  -e PUBLIC_URL=https://tms.example.com -e TRUST_PROXY=true \
  tms
```

Внутри образа приложение слушает порт 8080 (на него же смотрит встроенная проверка `api healthcheck`),
frontend лежит в `/app/web` (`STATIC_DIR`).
