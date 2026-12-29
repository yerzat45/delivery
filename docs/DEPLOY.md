# Деплой

Сервис собирается в один Docker-образ: бинарник Go отдаёт и API, и собранный frontend (SPA).
На сервере его запускает `deploy/docker-compose.yml` вместе с PostgreSQL и Caddy, который получает
сертификат Let's Encrypt и проксирует HTTPS на приложение.

```
Интернет ─▶ Caddy :80/:443 ─▶ app :8080 (API + SPA) ─▶ postgres :5432
```

Наружу открыты только порты 80 и 443. PostgreSQL и приложение доступны лишь внутри сети compose.

## Что нужно

- Linux-сервер с Docker и Docker Compose (v2), 1 ГБ памяти хватает.
- Домен, A-запись которого указывает на сервер. Порты 80 и 443 открыты: по ним Caddy получает сертификат.
- Ключи 2GIS (геокодер и MapGL), по желанию — доступ к ChatApp для WhatsApp.

## Первый запуск

```sh
git clone https://github.com/yerzat45/delivery.git
cd delivery/deploy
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

Запуск:

```sh
docker compose up -d --build
docker compose ps                  # app должен стать healthy
docker compose logs -f app         # миграции, «dispatcher account created»
```

Откройте `https://ДОМЕН/login` и войдите как диспетчер. Учётная запись создаётся один раз:
потом `ADMIN_PASSWORD` из `.env` можно убрать, на существующего пользователя он не влияет.
Курьерам пароли задаются в разделе «Курьеры».

## Обновление

```sh
cd delivery
git pull
cd deploy
docker compose up -d --build app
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
