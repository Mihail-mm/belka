# Data model (DRAFT v0.1)

> Scope: MVP (Stages 1–2 of [PLAN.md](../PLAN.md)). Post-MVP tables are sketched at the end and are **not** part of the first migration.

## 1. Principles

| Principle | Decision |
|-----------|----------|
| Database | PostgreSQL 17 in a container on the VPS (pgvector available for later RAG) |
| Access | `pgx` + `sqlc` (typed queries from SQL) **[RESEARCH]**; migrations with `goose` or `golang-migrate` **[RESEARCH]** |
| IDs | UUIDv7, generated in Go (time-ordered → good index locality, safe to expose in APIs and `callback_data`) |
| Time | All instants are `timestamptz` in UTC. Local times (ritual times) are `time` interpreted in `users.timezone` |
| Tenancy | Every row has `user_id`. Cross-table references use **composite FKs `(id, user_id)`**, so an item can never point to another user's project or context — enforced by the DB, not only by code |
| Enumerations | `text` + `CHECK` (simpler to migrate than `ENUM` types) |
| Lists | One `items` table with a `list` column, not one table per GTD list. Moving between lists is an `UPDATE` |
| Done | `completed_at IS NOT NULL` — an item keeps its list, so "done" history stays meaningful |
| Deletion | Hard delete. Deleting a user cascades to all their data. Deleting a project deletes its steps (and their reminders). A context used by open next actions cannot be deleted (checked in code; the CHECK on `items` backs it up), nor can the last one; completed actions lose the reference (`ON DELETE SET NULL (context_id)`) and keep their history. To keep a project's history, set its status to `dropped` instead of deleting it |
| Scheduler | Reminders are rows in the DB (source of truth). The in-memory scheduler only holds a timer for the nearest `fire_at` |

## 2. Entity–relationship diagram

```mermaid
erDiagram
    users ||--|{ user_identities : "signs in via"
    users ||--|| user_settings : has
    users ||--o{ contexts : owns
    users ||--o{ projects : owns
    users ||--o{ items : owns
    users ||--o{ reminders : receives
    users ||--o{ reviews : completes
    users ||--o| tg_dialog_states : "has bot dialog"
    projects |o--o{ items : "contains steps"
    contexts |o--o{ items : "tags next actions"
    items |o--o{ reminders : triggers

    users {
        uuid id PK
        text locale "ru | en"
        text timezone "IANA, default Asia/Tbilisi"
        timestamptz bot_blocked_at "nullable"
        timestamptz created_at
    }
    user_identities {
        text provider PK "telegram (later: google, email)"
        text external_id PK "Telegram user id"
        uuid user_id FK
        timestamptz created_at
    }
    user_settings {
        uuid user_id PK
        boolean daily_review_enabled "default true"
        time daily_review_time "local, default 21:00"
        smallint weekly_review_dow "0=Sun..6=Sat"
        boolean weekly_review_enabled "default true"
        time weekly_review_time "local, default 18:00"
        boolean morning_agenda_enabled "default true"
        time morning_agenda_time "local, default 08:00"
        boolean evening_agenda_enabled "default true"
        time evening_agenda_time "local, default 21:00"
        timestamptz updated_at
    }
    contexts {
        uuid id PK
        uuid user_id FK
        text name "unique per user, case-insensitive"
        int position
        timestamptz created_at
    }
    projects {
        uuid id PK
        uuid user_id FK
        text title
        text outcome "done criterion"
        text plan "rough plan"
        text status "active | someday | done | dropped"
        timestamptz completed_at
        timestamptz created_at
        timestamptz updated_at
    }
    items {
        uuid id PK
        uuid user_id FK
        text list "inbox | trash | notes | waiting | calendar | someday | next"
        text content
        text source "text | voice"
        text voice_file_id "Telegram file_id"
        text transcription "none | pending | done | failed"
        uuid project_id FK "nullable"
        uuid context_id FK "required when list = next"
        timestamptz due_at "required when list = calendar"
        boolean due_all_day
        text waiting_for "required when list = waiting"
        timestamptz waiting_since
        timestamptz waiting_expected_at
        timestamptz completed_at
        timestamptz created_at
        timestamptz updated_at
    }
    reminders {
        uuid id PK
        uuid user_id FK
        uuid item_id FK "null for rituals"
        text kind "item_due | waiting_followup | daily_review | weekly_review | morning_agenda | evening_agenda"
        timestamptz fire_at
        timestamptz sent_at
        timestamptz created_at
    }
    reviews {
        uuid id PK
        uuid user_id FK
        text kind "daily | weekly"
        timestamptz completed_at
    }
    tg_dialog_states {
        uuid user_id PK
        jsonb state "bot-adapter state, e.g. clarify step"
        timestamptz updated_at
    }
```

### GTD list → storage mapping

| # | GTD list | Storage |
|---|----------|---------|
| 1 | Inbox | `items.list = 'inbox'` |
| 2 | Trash | `items.list = 'trash'` (`/trash` and the board's trash: back to the Inbox or deleted for good, by hand only; the latest trashed first by `trashed_at`, set whenever an item goes to the trash and cleared when it is restored, 00018) |
| 3 | Notes | `items.list = 'notes'` |
| 4 | Waiting | `items.list = 'waiting'` + `waiting_for`, `waiting_since`, `waiting_expected_at` |
| 5 | Calendar | `items.list = 'calendar'` + `due_at`, `due_all_day` |
| 6 | Someday/Maybe | `items.list = 'someday'`; whole projects via `projects.status = 'someday'` |
| 7 | Next actions | `items.list = 'next'` + required `context_id` |
| 8 | Projects | `projects`; their steps are `items` with `project_id` |
| 9 | **[OPEN]** | If it is "Done" — already covered by `completed_at`; if "Contexts" — `contexts`. No schema change expected |

## 3. DDL (first migration, target)

```sql
CREATE TABLE users (
    id             uuid PRIMARY KEY,
    locale         text NOT NULL CHECK (locale IN ('ru', 'en')),
    timezone       text NOT NULL DEFAULT 'Asia/Tbilisi',  -- validated in Go via time.LoadLocation
    bot_blocked_at timestamptz,                            -- user blocked the bot: stop sending
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE user_identities (
    provider    text NOT NULL CHECK (provider IN ('telegram')),
    external_id text NOT NULL,
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, external_id)
);
CREATE INDEX ON user_identities (user_id);

CREATE TABLE user_settings (
    user_id            uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    daily_review_enabled  boolean NOT NULL DEFAULT true,
    daily_review_time  time     NOT NULL DEFAULT '21:00',
    weekly_review_dow  smallint NOT NULL DEFAULT 0 CHECK (weekly_review_dow BETWEEN 0 AND 6),
    weekly_review_enabled boolean NOT NULL DEFAULT true,
    weekly_review_time time     NOT NULL DEFAULT '18:00',
    morning_agenda_enabled boolean NOT NULL DEFAULT true,
    morning_agenda_time    time    NOT NULL DEFAULT '08:00',
    evening_agenda_enabled boolean NOT NULL DEFAULT true,
    evening_agenda_time    time    NOT NULL DEFAULT '21:00',
    updated_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE contexts (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 64),
    position   int  NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id)
);
CREATE UNIQUE INDEX ON contexts (user_id, lower(name));

CREATE TABLE projects (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title        text NOT NULL CHECK (length(title) > 0),
    outcome      text NOT NULL CHECK (length(outcome) > 0),
    plan         text NOT NULL DEFAULT '',
    status       text NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active', 'someday', 'done', 'dropped')),
    completed_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    CHECK ((status IN ('done', 'dropped')) = (completed_at IS NOT NULL))
);
CREATE INDEX ON projects (user_id, status);

CREATE TABLE items (
    id                  uuid PRIMARY KEY,
    user_id             uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    list                text NOT NULL
                        CHECK (list IN ('inbox', 'trash', 'notes', 'waiting', 'calendar', 'someday', 'next')),
    content             text NOT NULL DEFAULT '',
    description         text,                 -- the user's own details beside the title (00017)
    trashed_at          timestamptz,          -- set exactly while list = 'trash' (00018)
    recurrence          text NOT NULL DEFAULT '', -- '' | daily | weekly | monthly: completing makes the next occurrence (00019)
    recurrence_time     time,                 -- intended local time when a DST gap shifted this occurrence (00020)
    recurrence_day      smallint,             -- monthly: the day of the month it repeats on, set exactly when monthly
    source              text NOT NULL CHECK (source IN ('text', 'voice')),
    voice_file_id       text,
    transcription       text NOT NULL DEFAULT 'none'
                        CHECK (transcription IN ('none', 'pending', 'done', 'failed')),
    project_id          uuid,
    context_id          uuid,
    due_at              timestamptz,
    due_all_day         boolean NOT NULL DEFAULT false,
    waiting_for         text,
    waiting_since       timestamptz,
    waiting_expected_at timestamptz,
    completed_at        timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    FOREIGN KEY (project_id, user_id) REFERENCES projects (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (context_id, user_id) REFERENCES contexts (id, user_id) ON DELETE SET NULL (context_id),
    CHECK (source = 'text' OR voice_file_id IS NOT NULL),
    CHECK (list <> 'next'     OR context_id  IS NOT NULL OR completed_at IS NOT NULL),
    CHECK (list <> 'calendar' OR due_at      IS NOT NULL),
    CHECK (list <> 'waiting'  OR (waiting_for IS NOT NULL AND waiting_since IS NOT NULL))
);
CREATE INDEX ON items (user_id, list, created_at) WHERE completed_at IS NULL;
CREATE INDEX ON items (project_id) WHERE project_id IS NOT NULL;
CREATE INDEX ON items (context_id) WHERE context_id IS NOT NULL;
CREATE INDEX ON items (transcription) WHERE transcription = 'pending';

CREATE TABLE reminders (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id    uuid,
    kind       text NOT NULL
               CHECK (kind IN ('item_due', 'waiting_followup', 'daily_review', 'weekly_review',
                               'morning_agenda', 'evening_agenda')),
    fire_at    timestamptz NOT NULL,
    sent_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (item_id, user_id) REFERENCES items (id, user_id) ON DELETE CASCADE,
    CHECK ((kind IN ('item_due', 'waiting_followup')) = (item_id IS NOT NULL))
);
CREATE INDEX ON reminders (fire_at) WHERE sent_at IS NULL;
-- exactly one pending occurrence of each ritual per user
CREATE UNIQUE INDEX ON reminders (user_id, kind) WHERE sent_at IS NULL AND item_id IS NULL;

CREATE TABLE reviews (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('daily', 'weekly')),
    completed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON reviews (user_id, kind, completed_at DESC);

-- The next actions chosen for a local day; the day's calendar items are in the plan anyway.
CREATE TABLE day_plan (
    user_id  uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    day      date        NOT NULL,
    item_id  uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, day, item_id)
);

-- Time spent on items, counted to the local day it started on: a running timer
-- (started_at, no seconds yet; at most one per user) or time logged afterwards (seconds).
CREATE TABLE time_entries (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id    uuid NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    day        date NOT NULL,
    started_at timestamptz,
    seconds    int CHECK (seconds >= 0),
    CHECK (started_at IS NOT NULL OR seconds IS NOT NULL)
);
CREATE UNIQUE INDEX time_entries_one_running ON time_entries (user_id) WHERE seconds IS NULL;

CREATE TABLE tg_dialog_states (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    state      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
```

## 4. Behavioural rules the schema relies on

1. **Registration** (one transaction): `users` → `user_identities` → `user_settings` → default `contexts` (names in the chosen locale: Home, Work, Calls, Internet, 15 minutes) → pending `daily_review` and `weekly_review` reminders.
2. **Capture never waits for STT**: a voice message is inserted with `transcription = 'pending'`, `content = ''`, its Telegram `voice_file_id` and `voice_message_id`, and the user gets an instant reply. A background worker claims it (`transcription_started_at`, a 5-minute lease, so a message whose worker died is claimed again), downloads the audio from Telegram by `file_id`, transcribes it, stores `content` with `transcription = 'done'` and replies to the voice message with the transcript. A failure is retried (`transcription_attempts`, `transcription_retry_at`: after 30 s, then 60 s); after the third the item is deleted and the user is asked to send it again. Until it has content the item is not offered for clarifying. (Migrations 00004–00005 add the worker columns.)
3. **Rituals are self-rescheduling rows**: when a ritual reminder is sent, the next occurrence of that ritual (the first local time after now, so a long downtime does not send a backlog) is inserted in the same transaction. Changing ritual times, turning a ritual on or off, or changing the timezone replaces the pending rows (the partial unique index guarantees there is only one per ritual); a ritual that is off has none.
4. **Reminder delivery is at-least-once**: send first, then set `sent_at`. A crash between the two gives a duplicate, never a lost reminder. If Telegram answers "blocked by user", set `users.bot_blocked_at` and skip that user; their rituals stop. When the user unblocks the bot (a `my_chat_member` update), `bot_blocked_at` is cleared and the rituals are scheduled again.
5. **Item reminders**: entering `calendar` creates an `item_due` reminder (at `due_at`, or at 09:00 of the day in the user's timezone for all-day items — the evening `daily_review_time` would come too late on the day itself); entering `waiting` with `waiting_expected_at` creates a `waiting_followup` at 09:00 of that day in the user's timezone. Snoozing a follow-up sets a new `waiting_expected_at` and replaces the pending follow-up (one transaction, so a double tap leaves one). Leaving the list or completing deletes the pending reminder.
6. **Tenant scoping**: every query has `WHERE user_id = $1`; repository methods take `userID` as the first argument. Integration tests assert that user A cannot read or modify user B's rows.

## 5. Post-MVP (sketch, not in the first migration)

| Table | Purpose |
|-------|---------|
| `action_policies (user_id, action_type, mode)` | `ask / auto / off` confirmation policy for assistant actions |
| `goals`, `goal_progress` | goals and progress |
| `time_entries` | time log ("хронометраж") |
| `kb_documents`, `kb_chunks (embedding vector(N))` | knowledge base and RAG (pgvector); notes migrate from `items.list = 'notes'` |
| `tg_sessions (user_id, ciphertext bytea, key_version)` | userbot sessions, encrypted at application level (ADR) |
| `subscriptions`, `payments` | billing (provider **[RESEARCH]**, see risks) |
