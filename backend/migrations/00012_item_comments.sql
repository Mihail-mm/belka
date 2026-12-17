-- +goose Up
-- Comments on an item, written on the board, replace its single notes field. Each
-- non-empty note becomes the item's first comment, dated when the item last changed.
CREATE TABLE item_comments (
    id         uuid        PRIMARY KEY,
    item_id    uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    body       text        NOT NULL CHECK (body <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    edited_at  timestamptz
);
CREATE INDEX ON item_comments (item_id, created_at);

INSERT INTO item_comments (id, item_id, body, created_at)
SELECT gen_random_uuid(), id, notes, updated_at FROM items WHERE notes <> '';

ALTER TABLE items DROP COLUMN notes;

-- +goose Down
ALTER TABLE items ADD COLUMN notes text NOT NULL DEFAULT '';
UPDATE items i SET notes = c.notes
FROM (SELECT item_id, string_agg(body, E'\n\n' ORDER BY created_at) AS notes
      FROM item_comments GROUP BY item_id) c
WHERE c.item_id = i.id;
DROP TABLE item_comments;
