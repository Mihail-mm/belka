-- +goose Up
-- The user's own description of an item: the details that do not belong in its title.
-- google_description stays what the item's Google event says.
ALTER TABLE items ADD COLUMN description text;

-- +goose Down
ALTER TABLE items DROP COLUMN description;
