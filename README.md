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
