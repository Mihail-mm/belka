# Belka — Project Plan (DRAFT v0.1)

> Status: draft for discussion. Nothing here is final until approved.
> Items marked **[OPEN]** need a decision; items marked **[RESEARCH]** need a comparison with sources before deciding.

## 1. Vision

Belka is a personal assistant for people with ADHD who get distracted and forget things instantly.
Core loop: **see → capture (voice/text, in seconds) → forget → the system sorts and reminds**.

The method is GTD as taught by A. R. Votyakov ("9 lists"). Later the assistant grows into:
knowledge base with RAG, goals and progress, daily plan analysis, and Telegram chat management.

Audience: the author first, then friends, then a paid subscription. Users are in Georgia; UI in Russian and English.

## 2. Methodology → domain model

From the course PDF (the full course is not studied yet — **[OPEN]** access via Claude in Chrome on the author's machine).

| # | List | Meaning |
|---|------|---------|
| 1 | Inbox | everything captured lands here unprocessed |
| 2 | Trash | not actionable, not interesting (~30% of inbox) |
| 3 | Notes | reference info, nothing to do; later feeds the knowledge base |
| 4 | Waiting | delegated: who, since when, expected by when |
| 5 | Calendar | hard date/time only |
| 6 | Someday/Maybe | not now, not sure when; reviewed weekly |
| 7 | Next actions | single-step tasks, each with exactly one context |
| 8 | Projects | multi-step: done criterion, rough plan, first step |
| 9 | **[OPEN]** | not identified from the PDF (candidates: contexts, time log, done) |

Processing (clarify) flow, one item at a time ("one crisis at a time"):

```
What is it? → Actionable?
  no  → Trash | Notes
  yes → Mine?          no  → Waiting (who, since)
        Now?           no  → Calendar (fixed date) | Someday
        Single step?   no  → Project (criterion, plan, first step → back to "Single step?")
        < 2 minutes?   yes → bot asks "do it now?" → done
                       no  → Next actions (+ context)
```

Rituals: daily inbox processing (evening) and weekly review. Their times are user settings,
stored in the DB and applied immediately, without restarting anything.

Contexts: defaults are Home, Work, Calls, Internet, 15 minutes; users can add, rename and delete their own.

Add-on (later): time log ("хронометраж") for recording what was done.

## 3. Decisions so far

| Topic | Decision |
|-------|----------|
| Backend | Go |
| Frontends | Telegram bot (MVP) → React web → mobile app |
| DB | PostgreSQL 17 with pgvector in a container on the same VPS; encrypted restic backups to Cloudflare R2 |
| Repo | Monorepo |
| Tenancy | Multi-user from day one (every row owned by `user_id`) |
| i18n | RU + EN from day one, user-selectable |
| Voice | In MVP (speech-to-text via external API) |
| LLM | External API allowed; cheapest suitable one **[RESEARCH]** |
| Assistant actions | Performs actions; confirmation policy is a per-user, per-action-type setting (`ask` / `auto` / `off`) in the DB. Defaults: `ask` for anything sent on the user's behalf or destructive |
| Settings | User and system settings in the DB, applied at runtime without restarts |
| Telegram chats | Full scope incl. userbot (MTProto); ban risk accepted for the author's account |
| Infra | One Webdock VPS with Docker Compose (production and staging); budget "as low as possible" |
| License | Proprietary (closed); repo stays **public** for now with an "All rights reserved" LICENSE |
| Process | GitHub Issues/Projects, best practices (CI, linters, tests, ADRs) |
| Language | Code and docs in English |
| Commits | Claude only makes local changes; the author reviews and commits |

## 4. Architecture (proposal)

- **Modular monolith in Go**: one binary, clear module boundaries (hexagonal: domain / application / adapters).
  Cheapest to run and operate; modules can be split out later if needed.
- Modules: `identity` (users, Telegram link), `settings`, `capture`, `gtd` (items, lists, projects, contexts),
  `clarify` (processing flow), `scheduler` (reminders, reviews), `transcription`, `i18n`, later `llm`, `kb`, `tgchats`, `goals`.
- Adapters: Telegram Bot API (long polling in MVP — no domain or TLS needed), STT provider, Postgres.
- Background jobs/reminders: no extra infra (Redis etc.). The scheduler keeps due reminders in memory and touches the DB
  only on changes instead of polling it.
- Runtime settings: written through the `settings` service, which updates its in-process cache on write. No `LISTEN/NOTIFY`:
  with one replica there is no one else to notify.
- Single replica is a hard constraint (one `belka` container per environment; a deploy replaces it): Telegram allows
  one `getUpdates` consumer, and the scheduler timer must exist once.
- Interfaces kept provider-agnostic (`Transcriber`, `LLM`, `Notifier`) so providers can be swapped by config.

Detailed design (draft):

- [docs/design/data-model.md](design/data-model.md) — DB principles, ER diagram, DDL of the first migration, behavioural rules.
- [docs/design/uml.md](design/uml.md) — components, domain classes, clarify flow, item lifecycle, sequences, deployment.
- [docs/design/api.md](design/api.md) — use cases, HTTP API endpoints, Telegram commands and `callback_data`.

Monorepo layout (approved):

```
/backend      Go module (cmd/, internal/<module>/, migrations/)
/web          React (later)
/mobile       (later)
/deploy       Compose files, deploy/backup scripts and systemd units for the VPS, local dev (docker compose)
/docs         PLAN.md, design/, adr/, research/
```

## 5. Infrastructure (current)

Operating details are in [docs/DEPLOYMENT.md](DEPLOYMENT.md).

- One Webdock VPS (Ubuntu 24.04) with **Docker Compose**; no Kubernetes. Production and an isolated staging bot run
  side by side as separate Compose projects, each with its own bot token and database.
- Postgres: `pgvector/pgvector:pg17` in a container with a local volume, not exposed outside the host.
- Backups: `pg_dump` streamed into **restic** on Cloudflare R2, encrypted. Daily (kept 14 days) and before every
  production deploy (last 10 kept); a failed pre-deploy backup stops the deploy, and any failed backup sends a Telegram
  alert to the admin.
- Domain with public HTTPS (one Caddy for production and staging) for Google sign-in redirects; the bot itself
  still uses long polling. Only `/oauth/google/*` is exposed.
- CI: GitHub Actions (lint, test, build image → GHCR, tagged with the commit SHA only).
- CD: a merge to `main` deploys production over SSH as a restricted account that may only run the root-owned deploy
  script. The script pins the image by SHA, waits for `/readyz` and 30 more seconds of stable uptime, and rolls back to
  the previous image otherwise. Staging is deployed manually from any ref via a `workflow_dispatch` workflow.
- Secrets: root-only env files under `/etc/belka/` on the VPS; deploy SSH keys in GitHub Environments. No Vault.
  Per-user secrets (Telegram userbot sessions, OAuth tokens) are encrypted at the application level in the DB — design in an ADR later.

## 6. Roadmap

Deadline: **MVP by 2026-12-31**. Capacity: ~5 h/day (~130 h until the deadline).

### Stage 0 — Foundation (≈ Dec 5–8)
- Research docs: LLM prices, STT prices, VPS/k3s hosting, domain, Go libraries (Telegram, queue, migrations).
- ADRs for the key choices.
- Monorepo skeleton, Go module, linters (golangci-lint), Makefile, docker compose for local Postgres, migrations.
- CI pipeline. GitHub Project board and issues for Stage 1.

### Stage 1 — MVP: capture and lists (≈ Dec 9–20)
- Telegram bot: `/start`, language choice, user registration (multi-tenant).
- Capture: text and voice (transcribed) → Inbox, in a single message with no extra steps.
- Clarify flow with inline buttons, one item at a time.
- Lists 1–8, projects (criterion, plan, first step), contexts (defaults + custom).
- Browse lists and mark done.

### Stage 2 — MVP: reminders and reviews (≈ Dec 21–27)
- Calendar items with reminders.
- Daily inbox-processing nudge and weekly review guided by the bot; times set in settings at runtime.
- Waiting-list follow-ups.

### Stage 3 — Ship (≈ Dec 28–31)
- Deploy to the VPS (Docker Compose, Postgres on the same host, backups to R2), basic monitoring/logs, onboarding for friends.

### After MVP (2027, order to be agreed)
1. Goals, progress, daily plan vs actual, time log, Google Calendar sync.
2. LLM: auto-sorting the inbox, urgency/importance, assistant actions.
3. Knowledge base and RAG (pgvector).
4. React web app.
5. Telegram chats: summaries, tasks from chats, channel cleanup, auto-replies (userbot, MTProto).
6. Mobile app.
7. Subscriptions and billing.

## 7. Risks

- **Deadline vs scope**: ~130 h is tight; the MVP scope above is the maximum, so cut first from Stage 2.
- **Userbot**: violates Telegram automation rules → account ban risk; storing other people's messages is a
  privacy/legal concern once friends or paying users are involved. Keep it opt-in and per-user.
- **Public repo + proprietary license**: code is visible to everyone; never commit secrets, add a LICENSE file making the terms explicit.
- **Course content is copyrighted**: use it to design the logic only; do not copy it into the repo.
- **Single VPS** = single point of failure for both the bot and the database; accepted for the first months. Data
  survives through the off-site backups, but a host loss can cost up to a day of changes (last daily or pre-deploy
  snapshot) plus the time to rebuild the host.

## 8. Open questions

1. 9th list — from the course (needs Chrome access on the author's machine).
