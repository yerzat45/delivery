#!/usr/bin/env bash
# Обновление сервиса на сервере до коммита из main. Его вызывает GitHub Actions (задача deploy в CI)
# по deploy-ключу: в authorized_keys пользователя deploy ключ привязан к этому скрипту
# (command="…/update.sh"), коммит приходит в SSH_ORIGINAL_COMMAND, токен GHCR — во входном потоке.
# Вручную: deploy/update.sh <полный-sha-коммита-из-main>
#
# Образ берётся готовым из ghcr.io (его собирает CI), на сервере ничего не собирается.
# Миграции применяются при старте приложения.

# Всё тело в функции: bash прочитает её целиком до запуска, и git reset, меняющий
# этот файл, не помешает выполнению.
main() {
	set -euo pipefail
	local repo_dir image_repo sha token
	repo_dir="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.." && pwd)"
	image_repo="ghcr.io/yerzat45/delivery"

	sha="${SSH_ORIGINAL_COMMAND:-${1:-}}"
	if [[ ! "$sha" =~ ^[0-9a-f]{40}$ ]]; then
		echo "нужен полный sha коммита" >&2
		exit 2
	fi

	cd "$repo_dir"
	git fetch --quiet origin main
	if ! git merge-base --is-ancestor "$sha" origin/main; then
		echo "коммит $sha не из main" >&2
		exit 2
	fi
	git reset --quiet --hard "$sha"

	cd deploy
	# Образ из этого коммита: compose берёт APP_IMAGE из .env.
	if grep -q '^APP_IMAGE=' .env; then
		sed -i "s|^APP_IMAGE=.*|APP_IMAGE=$image_repo:$sha|" .env
	else
		printf '\nAPP_IMAGE=%s\n' "$image_repo:$sha" >>.env
	fi

	# Токен GHCR (GITHUB_TOKEN задачи CI, живёт до её конца) — если передан во входном потоке.
	token=""
	if [ ! -t 0 ]; then
		token="$(head -c 4096 || true)"
	fi
	if [ -n "$token" ]; then
		printf '%s' "$token" | docker login ghcr.io -u deploy --password-stdin >/dev/null
	fi

	docker compose pull --quiet app
	# Caddy обновляем, только если его уже запустили вручную (первый запуск — после того,
	# как домен указывает на сервер, иначе Let's Encrypt отклонит выпуск сертификата).
	local services=(app)
	if [ -n "$(docker compose ps -aq caddy)" ]; then
		services+=(caddy)
	fi
	docker compose up -d --remove-orphans "${services[@]}"
	if [ -n "$token" ]; then docker logout ghcr.io >/dev/null; fi

	# Ждём, пока приложение станет healthy (миграции — при старте).
	local status=""
	for _ in $(seq 1 60); do
		status="$(docker inspect -f '{{.State.Health.Status}}' "$(docker compose ps -q app)" 2>/dev/null || true)"
		[ "$status" = healthy ] && break
		sleep 2
	done
	if [ "$status" != healthy ]; then
		echo "app не стал healthy (status=$status)" >&2
		docker compose logs --tail=50 app >&2
		exit 1
	fi

	docker image prune -f >/dev/null
	echo "развёрнут $sha"
}

main "$@"
