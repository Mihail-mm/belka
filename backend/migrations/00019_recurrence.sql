-- +goose Up
ALTER TABLE items
    ADD COLUMN recurrence text NOT NULL DEFAULT '' CHECK (recurrence IN ('', 'daily', 'weekly', 'monthly')),
    ADD COLUMN recurrence_day smallint CHECK (recurrence_day BETWEEN 1 AND 31),
    ADD CHECK ((recurrence = 'monthly') = (recurrence_day IS NOT NULL));

-- +goose Down
ALTER TABLE items DROP COLUMN recurrence, DROP COLUMN recurrence_day;
