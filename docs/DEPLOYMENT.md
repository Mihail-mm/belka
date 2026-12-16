# Belka on Webdock

This runbook deploys the bot and PostgreSQL to one Ubuntu 24.04 VPS. The production
database is private to Docker Compose; only SSH is exposed, and the health endpoint
is bound to the VPS loopback interface. The bot uses Telegram long polling, so it
does not need a public domain or inbound webhook.

## GitHub setup

1. Protect `main` and require the `lint` and `test` jobs to pass before merging.
2. In GitHub, create the `production` Environment and add these environment secrets:
   - `DEPLOY_HOST`: VPS IP or DNS name.
   - `DEPLOY_USER`: `belkadeploy`.
   - `DEPLOY_SSH_KEY`: private key whose public half is installed for `belkadeploy`.
   - `DEPLOY_KNOWN_HOSTS`: verified `known_hosts` line for the VPS. Obtain the host key
     over a trusted channel; do not generate this value from an unverified CI scan.
3. Before the VPS is ready, leave the repository variable `DEPLOY_ENABLED` unset.
   Once bootstrap, the initial app start and all four environment secrets are ready,
   set `DEPLOY_ENABLED=true` in GitHub Actions variables to enable deploys.
4. Keep the GHCR package `ghcr.io/mihail-mm/belka` public, or configure a VPS-only
   read-only `read:packages` token with `docker login ghcr.io`.
5. The `deploy` job runs only for enabled pushes to `main`, after lint, integration tests and
   image publication. It serializes deployments and sends the exact commit SHA.
   Pull requests do not receive production secrets or deploy.

## VPS bootstrap

Create the new Webdock VPS with Ubuntu 24.04. Install Docker Engine and its Compose
plugin using [Docker's official Ubuntu instructions](https://docs.docker.com/engine/install/ubuntu/), and install `curl`.
Install the official restic binary at `/usr/local/bin/restic`, version 0.20.0 or newer; see the
[restic installation guide](https://restic.readthedocs.io/en/stable/020_installation.html).
Set the server timezone to UTC so the backup timer has a stable schedule. Allow
inbound SSH and deny other inbound ports in the Webdock firewall. If using
UFW, allow OpenSSH before enabling it. Do not open ports 5432 or 8080. Use a
non-root admin account for routine SSH access.

Create a dedicated Cloudflare R2 bucket and an API token scoped to that bucket. Use
R2's S3 endpoint and access keys; Cloudflare documents the [S3 API endpoint and
bucket-scoped tokens](https://developers.cloudflare.com/r2/get-started/s3/). Keep
the restic encryption password in a password manager separate from the VPS. The
backup script uses restic's `--stdin-from-command` so a failed database dump makes
the snapshot fail.

Copy the example files to `/etc/belka/runtime.env` and `/etc/belka/backup.env`, fill
in unique values, and set both files to root-only permissions:

```sh
sudo install -d -m 700 /etc/belka
sudo install -m 600 deploy/runtime.env.example /etc/belka/runtime.env
sudo install -m 600 deploy/backup.env.example /etc/belka/backup.env
sudoedit /etc/belka/runtime.env
sudoedit /etc/belka/backup.env
```

Generate the PostgreSQL password from URL-safe characters so it can also appear in
the database connection URL: `openssl rand -base64 36 | tr '+/' '-_' | tr -d '=\n'`.
Use a URL-safe value for `RESTIC_PASSWORD` as well, and save it in a password
manager before placing it on the VPS. Set `BELKA_ALERT_CHAT_ID` to your Telegram
user ID (for example, from @userinfobot); the install script refuses to run without
it. Send `/start` to the production bot once so it is allowed to message you.
Set `BELKA_DOMAIN` and `BELKA_STAGING_DOMAIN` as described in
[Public HTTPS](#public-https).

From a checkout of this repository, install the host scripts and systemd timer:

```sh
sudo bash deploy/install-host.sh
```

Initialize the backup repository through its systemd unit, which reads the
root-only environment file:

```sh
sudo systemctl start belka-backup@init.service
```

Create a separate SSH key pair for GitHub Actions. Add its public key to
`/home/belkadeploy/.ssh/authorized_keys` (mode `0600`, owner `belkadeploy`), and put
the private key and the verified host key in the GitHub `production` Environment.
The deploy account can only invoke the root-owned deploy script through sudo; it is
not added to the Docker group.

Before enabling automated deploys, log in to GHCR on the VPS if the package is
private, then perform the initial deployment:

```sh
# If GHCR is private, use a GitHub token with read:packages only:
read -rp 'GitHub username: ' ghcr_user
read -rsp 'GHCR read token: ' ghcr_token; printf '\n'
printf '%s' "$ghcr_token" | sudo docker login ghcr.io -u "$ghcr_user" --password-stdin
unset ghcr_token
```

The Compose files have no default image: every compose command needs `BELKA_IMAGE`,
which the deploy script records in `/var/lib/belka/image.env` (staging:
`/var/lib/belka-staging/image.env`). Pass that file as a second `--env-file` for
manual commands. For the first start, replace `SHA` with the 40-character tag from
the successful `image` job:

```sh
printf 'BELKA_IMAGE=ghcr.io/mihail-mm/belka:%s\n' 'SHA' | sudo tee /var/lib/belka/image.env
sudo docker compose --env-file /etc/belka/runtime.env --env-file /var/lib/belka/image.env -f /opt/belka/compose.yml up -d
curl --fail http://127.0.0.1:8080/readyz
```

After that, every successful merge to `main` is deployed automatically. The deploy
script accepts a release only if `/readyz` answers within 30 seconds and the container
then stays ready, without restarts, for 30 more seconds; otherwise it restores the
previous image.

Deploys do not update the installed Compose files and scripts. When a change touches
`deploy/`, run `sudo bash deploy/install-host.sh` (and
`sudo bash deploy/install-staging-host.sh`) from a checkout of that version.

## Isolated staging bot

Staging runs alongside production on the same VPS with a separate PostgreSQL volume,
database credentials, and Telegram bot token. It binds its health endpoint to
`127.0.0.1:8081`; it does not open a public port. Staging data is disposable and is
not included in production backups. The small VPS will run a second PostgreSQL
container and bot, so watch memory and disk usage while several testers use it.

1. Create a dedicated test bot with BotFather. Do not reuse the production bot
token. From a repository checkout on the VPS, create the root-only staging
configuration and enter the token and a unique URL-safe database password:

   ```sh
   sudo install -d -m 700 /etc/belka
   sudo install -m 600 deploy/staging.env.example /etc/belka/staging.env
   sudoedit /etc/belka/staging.env
   ```

   Generate the database password locally on the VPS with
   `openssl rand -base64 36 | tr '+/' '-_' | tr -d '=\n'` and enter it in
   `STAGING_POSTGRES_PASSWORD`.

2. Install the staging-only Compose file, deploy script, account, and sudo rule:

   ```sh
   sudo bash deploy/install-staging-host.sh
   ```

   This creates `belkastage`, which has no Docker group access and can use sudo
   only for `/usr/local/sbin/belka-staging-deploy`. Add a separate SSH key for this
   account; do not reuse the production deployment key. For example, on Windows:

   ```powershell
   ssh-keygen -t ed25519 -f "$env:USERPROFILE\.ssh\belka-staging" -C "belka-staging-github-actions"
   scp "$env:USERPROFILE\.ssh\belka-staging.pub" manmv@VPS_HOST:belka-staging.pub
   ssh manmv@VPS_HOST
   ```

   On the VPS, install the public key for the staging account:

   ```sh
   sudo tee -a /home/belkastage/.ssh/authorized_keys < /home/manmv/belka-staging.pub >/dev/null
   sudo chown belkastage:belkastage /home/belkastage/.ssh/authorized_keys
   sudo chmod 600 /home/belkastage/.ssh/authorized_keys
   rm /home/manmv/belka-staging.pub
   ```

3. In GitHub, create an Actions Environment named `staging`, allow deployments
   only from `main`, and add these environment secrets:
   `STAGING_DEPLOY_HOST` (the VPS host), `STAGING_DEPLOY_USER` (`belkastage`),
   `STAGING_DEPLOY_SSH_KEY` (the new private key), and
   `STAGING_DEPLOY_KNOWN_HOSTS` (the VPS host key verified over a trusted channel).
4. To deploy an open PR, go to Actions → **Deploy staging**, choose `main` as the
   workflow branch, and set `source_ref` to the PR branch name (or
   `refs/pull/<number>/merge`). The workflow tests that exact ref, builds and
   publishes an immutable SHA image, then deploys it to staging. Running the
   workflow again with another ref switches the staging bot to that version; it
   does not change production.
5. Test through the dedicated Telegram bot. From SSH, check staging readiness and
   the active image SHA:

   ```sh
   curl --fail http://127.0.0.1:8081/readyz
   sudo cat /var/lib/belka-staging/image.env
   ```

The staging database persists between deployments and receives that version's
migrations. Reset it only if its test data is disposable; never point staging at
the production database. Production and staging use separate Compose projects and
volumes.

## Public HTTPS

Google sign-in redirects back to the bot over HTTPS, so the VPS serves two names:
`BELKA_DOMAIN` for production and `BELKA_STAGING_DOMAIN` for staging. One Caddy
container (Compose project `belka-edge`, `/opt/belka-edge`) obtains Let's Encrypt
certificates for both and forwards only `/oauth/google/*` to the matching bot. It also
serves the home page (`/`) and the privacy policy (`/privacy`) from `deploy/site/`,
which the Google consent screen requires; every other path, including `/readyz`,
answers `404`.

1. Create DNS A records for both names pointing to the VPS address.
2. Allow inbound TCP 80 (certificate issuance) and 443. With ufw:
   `sudo ufw allow 80/tcp && sudo ufw allow 443/tcp`; also check the Webdock
   firewall in its dashboard.
3. Set both names in `/etc/belka/runtime.env` and run
   `sudo bash deploy/install-host.sh`. It validates the Caddyfile, starts Caddy, and
   reloads it after a change.
4. Check from any machine. A certificate error or a timeout means DNS or the
   firewall:

   ```sh
   curl -sS https://BELKA_DOMAIN/oauth/google/check; echo
   curl -sS -o /dev/null -w '%{http_code}\n' https://BELKA_DOMAIN/readyz
   curl -sS -o /dev/null -w '%{http_code}\n' https://BELKA_DOMAIN/privacy
   ```

   The first prints the bot's `404 page not found` (Caddy reached the bot), the
   second prints Caddy's `404` with an empty body, the third `200`.
   Repeat with `BELKA_STAGING_DOMAIN`. Caddy logs: `sudo docker logs belka-edge-caddy-1`.

## Google Calendar

Users connect their Google Calendar in `/settings`: Belka creates a separate «Belka»
calendar there and reads the primary calendar without changing it. It is off until
`BELKA_GOOGLE_CLIENT_ID` is set; then `BELKA_PUBLIC_URL`, `BELKA_GOOGLE_CLIENT_SECRET`
and `BELKA_TOKEN_KEY` are required and the bot refuses to start without them. Public
HTTPS must work first.

Production and staging need **separate Google Cloud projects**, not just separate
clients: Google revokes a user's access for all clients of a project at once, so
disconnecting on staging would silently cut production off for the same Google
account. Repeat steps 1–3 for each environment.

1. In [Google Cloud Console](https://console.cloud.google.com/) create a project and
   enable the **Google Calendar API** (APIs & Services → Library).
2. Configure the OAuth consent screen (Google Auth Platform):
   - Branding: app name, support email, home page `https://BELKA_DOMAIN/`, privacy
     policy `https://BELKA_DOMAIN/privacy`, authorized domain — the registered domain
     of `BELKA_DOMAIN`. Google does not publish the app without the two links; the
     staging project uses the same production links.
   - Audience: **External**, then **Publish app** so the status is **In production**.
     In "Testing" Google expires refresh tokens after 7 days.
   - Data access: add the scopes
     `https://www.googleapis.com/auth/calendar.app.created` and
     `https://www.googleapis.com/auth/calendar.events.readonly`.
   - Until Google verifies the app, users see an "unverified app" warning
     (Advanced → Go to Belka) and at most 100 users can connect.
3. Create an OAuth client (Clients → Create client → **Web application**) with the
   authorized redirect URI `https://BELKA_DOMAIN/oauth/google/callback`
   (`https://BELKA_STAGING_DOMAIN/oauth/google/callback` in the staging project);
   copy its ID and secret.
4. Generate a token key per environment: `openssl rand -base64 32`. It encrypts the
   users' refresh tokens in the database. Do not lose or change it: Belka can no
   longer use or revoke the stored tokens. Each user then has to press Disconnect in
   `/settings`, remove Belka's access in their Google Account
   (<https://myaccount.google.com/connections>; the bot says so) and connect again.
5. Set in `/etc/belka/runtime.env` (`STAGING_*` names in `/etc/belka/staging.env`):

   ```sh
   BELKA_PUBLIC_URL=https://BELKA_DOMAIN
   BELKA_GOOGLE_CLIENT_ID=...
   BELKA_GOOGLE_CLIENT_SECRET=...
   BELKA_TOKEN_KEY=...
   ```

6. Install the Compose files of this version once (`sudo bash deploy/install-host.sh`
   or `sudo bash deploy/install-staging-host.sh`) and deploy. The log line
   `Google Calendar is off: BELKA_GOOGLE_CLIENT_ID is not set` means the variables
   did not reach the container.
7. In the bot: `/settings` → «📅 Google Calendar» → Connect. After signing in, the
   page says the calendar is connected, the bot confirms in the chat, and a «Belka»
   calendar appears in Google Calendar.
8. Clarify an Inbox item into the Calendar: within seconds it appears in the «Belka»
   calendar (a timed item as a 30-minute event, without Google's own reminders —
   Belka reminds about it). Completing it renames the event to «✓ …». Items that
   were in the Calendar before connecting are copied too. Failed pushes are retried
   for as long as needed (`google push` in the log). If the user revokes access or
   deletes the «Belka» calendar, Belka forgets the connection and tells them in the
   chat.
9. Changes in Google come back every 2 minutes (`google pull` in the log on errors),
   for events from a day ago to 30 days ahead:
   - an event created, renamed or moved in the «Belka» calendar becomes or updates a
     Calendar item and its reminder; one deleted there sends the item to the trash;
   - events of the primary calendar appear in `/calendar` and the weekly review
     without ✓ and get reminders; they disappear once past, when deleted in Google,
     or on disconnect.

## Web board

Each image carries the board (`web/`, built into `/web` and served at `/app/`) and its
API (`/api/v1`); Caddy proxies both. In Telegram the board opens from the bot's menu
button as a Mini App and signs in by itself; in a browser it signs in with the Telegram
Login Widget. Only users who pressed Start in the bot can sign in.

1. Install the Caddyfile and Compose files of this version once (`sudo bash
   deploy/install-host.sh`, and `sudo bash deploy/install-staging-host.sh` for staging):
   they add `/app` and `/api` to Caddy and pass `BELKA_WEB_URL`.
2. Set the board's address: `BELKA_WEB_URL=https://BELKA_DOMAIN/app/` in
   `/etc/belka/runtime.env`, `STAGING_WEB_URL=https://BELKA_STAGING_DOMAIN/app/` in
   `/etc/belka/staging.env`. At startup the bot points its menu button there.
3. For the browser sign-in, tell each bot its domain: in @BotFather `/setdomain`, pick
   the bot, send `BELKA_DOMAIN` (production) or `BELKA_STAGING_DOMAIN` (staging bot).
   Without it the Login Widget answers "Bot domain invalid".
4. Deploy and open the bot: the menu button «Belka» opens the board. In a browser open
   `https://BELKA_DOMAIN/app/`.

## Voice capture

Voice messages are transcribed with OpenAI when an API key is set; without it the bot
answers that it understands only text. The audio is not stored by Belka: the worker
downloads it from Telegram by its `file_id` when it transcribes it and sends it to
OpenAI. Use a separate key for staging.

1. Add the key to the root-only environment file: `BELKA_OPENAI_API_KEY` in
   `/etc/belka/runtime.env`, or `STAGING_OPENAI_API_KEY` in `/etc/belka/staging.env`.
2. The Compose files pass the key since voice capture was added. Deploys do not update
   the installed Compose file, so install it once from a checkout of that version:
   `sudo bash deploy/install-host.sh` (production) or
   `sudo bash deploy/install-staging-host.sh` (staging).
3. Deploy, then check the log: `voice capture is off: BELKA_OPENAI_API_KEY is not set`
   means the key did not reach the container.

## First automated deployment check

Runs created before `DEPLOY_ENABLED=true` may show the `deploy` job as skipped;
they do not verify production deployment. After enabling it, use the next reviewed
merge to `main` as the smoke check:

1. In GitHub Actions, confirm `lint`, `test`, `image`, and `deploy` all finish with
   `success`. If `deploy` is skipped, check that `DEPLOY_ENABLED` is exactly `true`
   as a repository Actions variable. If it fails while connecting, verify the
   `production` Environment secrets and their values.
2. In the deploy job log, confirm the deploy script reports the same 40-character
   SHA as the pushed commit. The deploy script takes its required pre-deploy backup
   before restarting the bot; a backup failure must fail the job before the restart.
3. From an SSH session on the VPS, verify readiness and the recorded image:

   ```sh
   curl --fail --silent --show-error --output /dev/null --write-out '%{http_code}\n' http://127.0.0.1:8080/readyz
   sudo cat /var/lib/belka/image.env
   ```

   Readiness should return `200`; the image file should contain the image tagged with
   the commit SHA from the deploy job.
4. Confirm the snapshot repository is readable and contains the pre-deploy snapshot:

   ```sh
   sudo systemd-run --quiet --wait --pipe -p EnvironmentFile=/etc/belka/backup.env /usr/local/bin/restic --no-cache snapshots --tag predeploy
   ```

   If no snapshot appears, inspect the deploy job log and the backup service before
   relying on automated deploys. The daily timer runs at 02:15 UTC with up to a
   15-minute randomized delay; its first run is not required for this smoke check.

## Alerts

The production bot sends alerts to `BELKA_ALERT_CHAT_ID`:

- If any backup run fails (daily, pre-deploy, or prune), systemd starts
  `belka-alert@<unit>.service`.
- `belka-healthcheck.timer` probes `/readyz` every two minutes. If the bot has not
  been ready for a full minute, it alerts once and sends another message when the
  bot is ready again. `/readyz` only reports that the process has started; it does
  not check the database or Telegram.

Staging has no alerts. Nothing alerts if the whole VPS is down. Send a test alert
after installing:

```sh
sudo systemctl start belka-alert@test.service
```

## Backups and restore

The systemd timer runs a custom-format `pg_dump` directly into restic each day at
02:15 server time. No plaintext dump is written to disk. Daily snapshots are
encrypted and retained for 14 days. A pre-deploy snapshot is mandatory; a failed
backup stops deployment. After a successful deploy, old pre-deploy snapshots are
pruned to the latest 10. A failed backup sends an alert (see [Alerts](#alerts)).

Check the timer with the commands below. They run restic in a transient unit without
`$HOME`, and restic exits with an error when it cannot locate its cache directory,
so manual restic commands pass `--no-cache`.

```sh
systemctl list-timers belka-backup.timer
sudo systemd-run --quiet --wait --pipe -p EnvironmentFile=/etc/belka/backup.env /usr/local/bin/restic --no-cache snapshots
sudo systemd-run --quiet --wait --pipe -p EnvironmentFile=/etc/belka/backup.env /usr/local/bin/restic --no-cache check
```

Periodically restore a snapshot into a separate temporary database to verify the
whole recovery path, not just the snapshot index.

To restore a snapshot, first dump it to a protected temporary directory, then
restore into a separate temporary database. Do not overwrite production until the
recovery has been checked:

```sh
set -o pipefail
sudo install -d -m 700 /root/belka-restore
sudo systemd-run --quiet --wait --pipe -p EnvironmentFile=/etc/belka/backup.env /usr/local/bin/restic --no-cache dump latest belka.dump \
  | sudo tee /root/belka-restore/belka.dump >/dev/null
sudo sh -c 'docker compose --env-file /etc/belka/runtime.env --env-file /var/lib/belka/image.env -f /opt/belka/compose.yml exec -T postgres createdb -U belka belka_restore'
sudo sh -c 'docker compose --env-file /etc/belka/runtime.env --env-file /var/lib/belka/image.env -f /opt/belka/compose.yml exec -T postgres pg_restore -U belka -d belka_restore < /root/belka-restore/belka.dump'
```

Run the app's read-only/control queries against `belka_restore`, then remove the
temporary database and dump. Keep the restic encryption password outside the VPS.

## Deployment and rollback

The production Compose file is installed by the VPS bootstrap and remains root-owned.
GitHub Actions only selects an image SHA; it cannot upload a Compose file or run an
arbitrary command as root. The deploy script creates a tagged pre-deploy backup,
pulls the immutable image SHA, and restarts only the Belka service. It waits up to
one minute for `/readyz`. If readiness fails, it restores the previous app image.
PostgreSQL stays running. Updating Compose or host scripts is an administrator
operation over SSH and should be reviewed separately from routine app deployments.

Image rollback does not reverse SQL migrations. If a release made an incompatible
schema change, stop further deployments and restore the pre-deploy snapshot to a
separate database before deciding how to recover production data. Never run a
destructive down migration automatically.
