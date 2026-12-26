-- +goose Up
-- Preserve the intended local clock when a DST gap shifts one occurrence.
ALTER TABLE items ADD COLUMN recurrence_time time;

-- +goose Down
ALTER TABLE items DROP COLUMN recurrence_time;
