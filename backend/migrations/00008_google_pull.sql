-- +goose Up
-- Reading the user's Google calendars back into Belka.
--   google_event_id   the item's event in Google: for Belka's own items their ID without
--                     dashes, for events created in Google their Google ID
--   google_calendar   'belka' — the item lives in the «Belka» calendar (two-way);
--                     'primary' — a read-only copy of an event in the user's main calendar
--   google_synced_at  when Google last agreed with the item (a push or a pull); a pull only
--                     changes items it read after that, so a push that ended while it ran
--                     is not undone
--   google_accounts.pull_at  the next pull of the account; a claimed pull moves it on
ALTER TABLE items
    ADD COLUMN google_event_id text,
    ADD COLUMN google_calendar text CHECK (google_calendar IN ('belka', 'primary')),
    ADD COLUMN google_synced_at timestamptz,
    ADD CHECK ((google_event_id IS NULL) = (google_calendar IS NULL));
CREATE UNIQUE INDEX ON items (user_id, google_calendar, google_event_id) WHERE google_event_id IS NOT NULL;
UPDATE items
SET google_event_id = replace(id::text, '-', ''),
    google_calendar = 'belka',
    google_synced_at = CASE WHEN google_push_at IS NULL THEN now() END
WHERE list = 'calendar';

ALTER TABLE items DROP CONSTRAINT items_source_check;
ALTER TABLE items ADD CONSTRAINT items_source_check CHECK (source IN ('text', 'voice', 'google'));
ALTER TABLE items DROP CONSTRAINT items_voice_check;
ALTER TABLE items ADD CONSTRAINT items_voice_check
    CHECK (source <> 'voice' OR (voice_file_id IS NOT NULL AND voice_message_id IS NOT NULL));

ALTER TABLE google_accounts ADD COLUMN pull_at timestamptz NOT NULL DEFAULT now();
CREATE INDEX ON google_accounts (pull_at);

-- +goose Down
DELETE FROM items WHERE source = 'google';
ALTER TABLE google_accounts DROP COLUMN pull_at;
ALTER TABLE items DROP CONSTRAINT items_voice_check;
ALTER TABLE items ADD CONSTRAINT items_voice_check
    CHECK (source = 'text' OR (voice_file_id IS NOT NULL AND voice_message_id IS NOT NULL));
ALTER TABLE items DROP CONSTRAINT items_source_check;
ALTER TABLE items ADD CONSTRAINT items_source_check CHECK (source IN ('text', 'voice'));
ALTER TABLE items
    DROP COLUMN google_event_id,
    DROP COLUMN google_calendar,
    DROP COLUMN google_synced_at;
