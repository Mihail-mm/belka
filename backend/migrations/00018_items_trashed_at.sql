-- +goose Up
-- When an item was put in the trash: the trash is listed by it, and editing a trashed
-- item does not move it.
ALTER TABLE items ADD COLUMN trashed_at timestamptz;
UPDATE items SET trashed_at = updated_at WHERE list = 'trash';
ALTER TABLE items ADD CONSTRAINT items_trashed_at_check CHECK ((list = 'trash') = (trashed_at IS NOT NULL));

-- +goose Down
ALTER TABLE items DROP COLUMN trashed_at;
