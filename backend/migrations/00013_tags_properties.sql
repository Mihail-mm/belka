-- +goose Up
-- Tags and the user's own properties on an item, to filter the board by.
--   item_tags.tag        lowercase, without '#': #Work and #work are one tag
--   item_properties      "key: value" pairs, like a note's properties in Obsidian
CREATE TABLE item_tags (
    item_id uuid NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    tag     text NOT NULL CHECK (tag <> ''),
    PRIMARY KEY (item_id, tag)
);
CREATE INDEX ON item_tags (tag);

CREATE TABLE item_properties (
    item_id uuid NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    key     text NOT NULL CHECK (key <> ''),
    value   text NOT NULL,
    PRIMARY KEY (item_id, key)
);

-- +goose Down
DROP TABLE item_properties;
DROP TABLE item_tags;
