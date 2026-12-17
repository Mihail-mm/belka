-- +goose Up
-- The day plan: the next actions the user chose for a local day. The day's calendar
-- items are in the plan without being chosen.
CREATE TABLE day_plan (
    user_id  uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    day      date        NOT NULL,
    item_id  uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, day, item_id)
);

-- The time log: time spent on an item, counted to the local day it started on.
-- A running timer has started_at and no seconds yet; time logged afterwards has
-- seconds and no started_at.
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
CREATE INDEX ON time_entries (user_id, day);
CREATE INDEX ON time_entries (item_id);

-- +goose Down
DROP TABLE time_entries;
DROP TABLE day_plan;
