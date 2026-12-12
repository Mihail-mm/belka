#!/usr/bin/env bash
set -Eeuo pipefail

if [[ ${EUID} -ne 0 ]]; then
  echo "Run with sudo on the Ubuntu Webdock VPS." >&2
  exit 1
fi

repo_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
for tool in docker curl; do
  command -v "$tool" >/dev/null || { echo "Missing required command: $tool" >&2; exit 1; }
done
docker compose version >/dev/null
test -f /etc/belka/staging.env || { echo "Create /etc/belka/staging.env first; see docs/DEPLOYMENT.md." >&2; exit 1; }

install -d -m 0755 /opt/belka-staging /var/lib/belka-staging /etc/belka
install -m 0644 "$repo_dir/deploy/staging-compose.yml" /opt/belka-staging/compose.yml
install -m 0755 "$repo_dir/deploy/belka-staging-deploy" /usr/local/sbin/belka-staging-deploy
chmod 0600 /etc/belka/staging.env
# Earlier deploys kept only the SHA in /var/lib/belka-staging/current-image.
if [[ ! -e /var/lib/belka-staging/image.env && -r /var/lib/belka-staging/current-image ]]; then
  printf 'BELKA_IMAGE=ghcr.io/mihail-mm/belka:%s\n' "$(cat /var/lib/belka-staging/current-image)" > /var/lib/belka-staging/image.env
  rm /var/lib/belka-staging/current-image
fi

if ! id belkastage >/dev/null 2>&1; then
  useradd --create-home --shell /bin/bash belkastage
fi
install -d -o belkastage -g belkastage -m 0700 /home/belkastage/.ssh

install -d -m 0755 /etc/sudoers.d
printf '%s\n' 'belkastage ALL=(root) NOPASSWD: /usr/local/sbin/belka-staging-deploy' > /etc/sudoers.d/belkastage-belka-staging
chmod 0440 /etc/sudoers.d/belkastage-belka-staging
visudo -cf /etc/sudoers.d/belkastage-belka-staging

echo "Staging host installed. Add a dedicated public key to /home/belkastage/.ssh/authorized_keys."
