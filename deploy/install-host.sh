#!/usr/bin/env bash
set -Eeuo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "Run with sudo on the Ubuntu Webdock VPS." >&2
  exit 1
fi

repo_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
for tool in docker restic curl; do
  command -v "$tool" >/dev/null || { echo "Missing required command: $tool" >&2; exit 1; }
done
docker compose version >/dev/null
test -f /etc/belka/runtime.env || { echo "Create /etc/belka/runtime.env first; see docs/DEPLOYMENT.md." >&2; exit 1; }
test -f /etc/belka/backup.env || { echo "Create /etc/belka/backup.env first; see docs/DEPLOYMENT.md." >&2; exit 1; }
grep -Eq '^BELKA_ALERT_CHAT_ID=-?[0-9]+$' /etc/belka/runtime.env || { echo "Set BELKA_ALERT_CHAT_ID in /etc/belka/runtime.env; see docs/DEPLOYMENT.md." >&2; exit 1; }
for name in BELKA_DOMAIN BELKA_STAGING_DOMAIN; do
  grep -Eq "^$name=[a-z0-9.-]+$" /etc/belka/runtime.env || { echo "Set $name in /etc/belka/runtime.env; see docs/DEPLOYMENT.md." >&2; exit 1; }
done

install -d -m 0755 /opt/belka /opt/belka-edge /var/lib/belka /etc/belka
install -m 0644 "$repo_dir/deploy/edge-compose.yml" /opt/belka-edge/compose.yml
install -d -m 0755 /opt/belka-edge/caddy
install -m 0644 "$repo_dir/deploy/Caddyfile" /opt/belka-edge/caddy/Caddyfile
# Earlier installs kept the Caddyfile next to compose.yml.
rm -f /opt/belka-edge/Caddyfile
install -d -m 0755 /opt/belka-edge/site
install -m 0644 "$repo_dir"/deploy/site/*.html /opt/belka-edge/site/
install -m 0644 "$repo_dir/deploy/production-compose.yml" /opt/belka/compose.yml
install -m 0755 "$repo_dir/deploy/belka-deploy" /usr/local/sbin/belka-deploy
install -m 0755 "$repo_dir/deploy/belka-backup" /usr/local/sbin/belka-backup
install -m 0755 "$repo_dir/deploy/belka-alert" /usr/local/sbin/belka-alert
install -m 0644 "$repo_dir/deploy/belka-alert@.service" /etc/systemd/system/belka-alert@.service
install -m 0644 "$repo_dir/deploy/belka-backup@.service" /etc/systemd/system/belka-backup@.service
install -m 0644 "$repo_dir/deploy/belka-backup.timer" /etc/systemd/system/belka-backup.timer
install -m 0755 "$repo_dir/deploy/belka-healthcheck" /usr/local/sbin/belka-healthcheck
install -m 0644 "$repo_dir/deploy/belka-healthcheck.service" /etc/systemd/system/belka-healthcheck.service
install -m 0644 "$repo_dir/deploy/belka-healthcheck.timer" /etc/systemd/system/belka-healthcheck.timer
chmod 0600 /etc/belka/runtime.env /etc/belka/backup.env
# Earlier deploys kept only the SHA in /var/lib/belka/current-image.
if [[ ! -e /var/lib/belka/image.env && -r /var/lib/belka/current-image ]]; then
  printf 'BELKA_IMAGE=ghcr.io/mihail-mm/belka:%s\n' "$(cat /var/lib/belka/current-image)" > /var/lib/belka/image.env
  rm /var/lib/belka/current-image
fi

if ! id belkadeploy >/dev/null 2>&1; then
  useradd --create-home --shell /bin/bash belkadeploy
fi
install -d -o belkadeploy -g belkadeploy -m 0700 /home/belkadeploy/.ssh
install -d -m 0755 /etc/sudoers.d
printf '%s\n' 'belkadeploy ALL=(root) NOPASSWD: /usr/local/sbin/belka-deploy' > /etc/sudoers.d/belkadeploy-belka
chmod 0440 /etc/sudoers.d/belkadeploy-belka
visudo -cf /etc/sudoers.d/belkadeploy-belka

edge() {
  docker compose --env-file /etc/belka/runtime.env -f /opt/belka-edge/compose.yml "$@"
}
edge run --rm --no-deps caddy caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
edge up -d caddy
# up -d does not notice a changed Caddyfile; reload applies it without dropping connections.
edge exec caddy caddy reload --config /etc/caddy/Caddyfile --adapter caddyfile

systemctl daemon-reload
systemctl enable --now belka-backup.timer belka-healthcheck.timer
echo "Host files installed. Add the GitHub deploy public key to /home/belkadeploy/.ssh/authorized_keys."
