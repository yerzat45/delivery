#!/usr/bin/env bash
# Первичная настройка чистого сервера Ubuntu 24.04 (от root). Можно запускать повторно.
#   bash server-setup.sh "<публичный deploy-ключ для GitHub Actions>"
# Ставит Docker, swap 2 ГБ, firewall (наружу только 22, 80, 443), пользователя deploy,
# клонирует репозиторий в /opt/delivery. deploy/.env заполняется отдельно (docs/DEPLOY.md).
set -euo pipefail

DEPLOY_PUBKEY="${1:?передайте публичный deploy-ключ}"
REPO_URL="https://github.com/yerzat45/delivery.git"
APP_DIR=/opt/delivery

export DEBIAN_FRONTEND=noninteractive

# Дождаться, пока cloud-init и apt закончат доустановку.
cloud-init status --wait >/dev/null 2>&1 || true
while fuser /var/lib/dpkg/lock-frontend >/dev/null 2>&1; do sleep 5; done

apt-get update -q
apt-get install -y -q ca-certificates curl git ufw unattended-upgrades

# Docker из официального репозитория.
if ! command -v docker >/dev/null; then
	install -m 0755 -d /etc/apt/keyrings
	curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
	chmod a+r /etc/apt/keyrings/docker.asc
	. /etc/os-release
	echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $VERSION_CODENAME stable" \
		>/etc/apt/sources.list.d/docker.list
	apt-get update -q
	apt-get install -y -q docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
fi
systemctl enable --now docker

# Swap 2 ГБ: памяти всего 2 ГБ. Меньший /swapfile (бывает у провайдера) пересоздаётся.
if [ "$(stat -c %s /swapfile 2>/dev/null || echo 0)" -lt 2147483648 ]; then
	swapoff /swapfile 2>/dev/null || true
	rm -f /swapfile
	fallocate -l 2G /swapfile
	chmod 600 /swapfile
	mkswap /swapfile >/dev/null
fi
swapon --show=NAME --noheadings | grep -qx /swapfile || swapon /swapfile
grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >>/etc/fstab
echo 'vm.swappiness=10' >/etc/sysctl.d/99-swap.conf
sysctl -q -p /etc/sysctl.d/99-swap.conf

# Firewall: SSH, HTTP, HTTPS (443/udp — HTTP/3 у Caddy). PostgreSQL не публикуется в compose.
ufw default deny incoming >/dev/null
ufw default allow outgoing >/dev/null
ufw allow 22/tcp >/dev/null
ufw allow 80/tcp >/dev/null
ufw allow 443/tcp >/dev/null
ufw allow 443/udp >/dev/null
ufw --force enable >/dev/null

# Пользователь deploy: только для автодеплоя, ключ привязан к deploy/update.sh.
if ! id deploy >/dev/null 2>&1; then
	useradd --create-home --shell /bin/bash deploy
fi
usermod -aG docker deploy
install -d -m 700 -o deploy -g deploy /home/deploy/.ssh
echo "command=\"$APP_DIR/deploy/update.sh\",restrict $DEPLOY_PUBKEY" >/home/deploy/.ssh/authorized_keys
chown deploy:deploy /home/deploy/.ssh/authorized_keys
chmod 600 /home/deploy/.ssh/authorized_keys

# Репозиторий (публичный, доступ на чтение без ключа).
if [ ! -d "$APP_DIR/.git" ]; then
	git clone --quiet "$REPO_URL" "$APP_DIR"
fi
chown -R deploy:deploy "$APP_DIR"

echo "готово: docker $(docker --version | cut -d' ' -f3 | tr -d ,), swap $(free -m | awk '/Swap/{print $2}') МБ"
