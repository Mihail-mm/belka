-- Schema of docs/design/data-model.md §3.
-- +goose Up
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
    daily_review_time  time     NOT NULL DEFAULT '21:00',
    weekly_review_dow  smallint NOT NULL DEFAULT 0 CHECK (weekly_review_dow BETWEEN 0 AND 6),
    weekly_review_time time     NOT NULL DEFAULT '18:00',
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
    FOREIGN KEY (context_id, user_id) REFERENCES contexts (id, user_id),
    CHECK (source = 'text' OR voice_file_id IS NOT NULL),
    CHECK (list <> 'next'     OR context_id  IS NOT NULL),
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
               CHECK (kind IN ('item_due', 'waiting_followup', 'daily_review', 'weekly_review')),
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

CREATE TABLE tg_dialog_states (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    state      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE tg_dialog_states;
DROP TABLE reviews;
DROP TABLE reminders;
DROP TABLE items;
DROP TABLE projects;
DROP TABLE contexts;
DROP TABLE user_settings;
DROP TABLE user_identities;
DROP TABLE users;
