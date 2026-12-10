# belka
Belka is an app for people with ADHD who are constantly distracted and forget absolutely everything. This application will be based on the concept of the GTD methodology and 9 lists. All passing events are instantly added to the basket, and then sorted out manually or automatically


## Development

Requirements: Go (version in `backend/go.mod`), Docker, `make`, [golangci-lint](https://golangci-lint.run) v2.

```bash
cp .env.example .env    # then set BELKA_TELEGRAM_TOKEN (bot token from @BotFather)
make db-up              # Postgres + pgvector in Docker: belka (:5432), belka_test in memory (:5433)
make run                # applies migrations, starts the bot, serves /healthz and /readyz on :8080
make test               # unit tests
make test-integration   # unit + integration tests against belka_test
make lint
```

If `go` is not on `PATH`, pass it explicitly: `make test GO=~/.local/go/bin/go`.

Docs: [plan](docs/PLAN.md), [design](docs/design/).

Production deployment to Webdock: [runbook](docs/DEPLOYMENT.md).

## Implemented: Stages 0–3

The work described in the plan is implemented through merged [PRs #1–#14](https://github.com/Mihail-mm/belka/pulls?q=is%3Apr+is%3Amerged). The main capabilities are:

### Stage 0 — Foundation

- Product plan and design, Go backend, PostgreSQL migrations, local Docker Compose, CI, health/readiness endpoints, and Telegram bot registration and text capture ([PR #1](https://github.com/Mihail-mm/belka/pull/1)).

### Stage 1 — Capture and GTD lists

- Inbox clarification through inline buttons, including notes, trash, someday, next actions, waiting, calendar entries, and projects ([PR #2](https://github.com/Mihail-mm/belka/pull/2)).
- Reply-only answers to free-text questions, so unrelated messages are captured in the Inbox ([PR #3](https://github.com/Mihail-mm/belka/pull/3)).
- Browse and paginate lists, complete next actions, waiting items, and calendar items, and view projects ([PR #4](https://github.com/Mihail-mm/belka/pull/4)).
- Add, rename, and delete contexts, with checks for contexts still used by open actions ([PR #5](https://github.com/Mihail-mm/belka/pull/5)).
- Change language and timezone in `/settings` ([PR #7](https://github.com/Mihail-mm/belka/pull/7)).
- Ask again when a context is deleted while an Inbox clarification is waiting for its selection ([PR #10](https://github.com/Mihail-mm/belka/pull/10)).

### Stage 2 — Reminders and reviews

- Schedule calendar reminders, including all-day reminders at 09:00 in the user's timezone ([PR #6](https://github.com/Mihail-mm/belka/pull/6)).
- Configure daily Inbox-processing and weekly-review reminders in `/settings` ([PR #8](https://github.com/Mihail-mm/belka/pull/8)).
- Run a guided weekly review with `/review`, covering the Inbox, calendar, waiting list, projects, and someday items ([PR #9](https://github.com/Mihail-mm/belka/pull/9)).
- Set expected dates for waiting items, receive follow-up reminders, and snooze them ([PR #12](https://github.com/Mihail-mm/belka/pull/12)).

### Stage 3 — Deployment

- Deploy the application and PostgreSQL to Webdock from GitHub Actions, with rollback and encrypted PostgreSQL backups in Cloudflare R2 ([PR #11](https://github.com/Mihail-mm/belka/pull/11)).
- Check the deployed commit, readiness, and required pre-deploy backup after deployment ([PR #13](https://github.com/Mihail-mm/belka/pull/13)).
- Deploy a separately configured staging environment with its own database, credentials, bot token, and manual source-ref selection ([PR #14](https://github.com/Mihail-mm/belka/pull/14)).

See the [deployment runbook](docs/DEPLOYMENT.md) for production and staging operations.

### Scope notes

- Voice capture and speech-to-text are not implemented yet; text capture is available ([PR #1](https://github.com/Mihail-mm/belka/pull/1)).
- The deployment uses Docker Compose with the application and PostgreSQL on one Webdock VPS. This differs from the original plan's k3s and managed-Postgres target; see the [deployment runbook](docs/DEPLOYMENT.md).
