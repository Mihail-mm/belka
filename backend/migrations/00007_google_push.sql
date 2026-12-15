-- +goose Up
-- Pushing calendar items to the user's «Belka» Google calendar.
--   google_push_at       the item is due for a push at this time; NULL when Google has it
--   google_push_attempts failed pushes in a row, for the retry delay
-- Items are marked whether or not the user is connected: on connecting, the open ones
-- are pushed at once.
ALTER TABLE items
    ADD COLUMN google_push_at timestamptz,
    ADD COLUMN google_push_attempts integer NOT NULL DEFAULT 0;
CREATE INDEX ON items (google_push_at) WHERE google_push_at IS NOT NULL;
UPDATE items SET google_push_at = now() WHERE list = 'calendar' AND completed_at IS NULL;

-- +goose Down
ALTER TABLE items
    DROP COLUMN google_push_at,
    DROP COLUMN google_push_attempts;
