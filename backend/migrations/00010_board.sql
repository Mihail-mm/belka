-- +goose Up
-- The web board.
--   items.notes              the user's free-form notes on an item, edited on the board
--   item_media.thumb_file_id a video's thumbnail in Telegram: the board shows it instead of
--                            a video too large for the Bot API to download (over 20 MB)
ALTER TABLE items ADD COLUMN notes text NOT NULL DEFAULT '';
ALTER TABLE item_media ADD COLUMN thumb_file_id text;

-- +goose Down
ALTER TABLE item_media DROP COLUMN thumb_file_id;
ALTER TABLE items DROP COLUMN notes;
