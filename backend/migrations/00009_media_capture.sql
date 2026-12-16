-- +goose Up
-- Photos, videos and forwarded messages in the Inbox.
--   forward_from, forward_url  where a forwarded message came from: the author or chat,
--                              and for a public channel a link to the original post
--   media_group_id             Telegram's album ID: the messages of one album are one item
--   caption_prompt_id          the bot's "what is it?" message for media sent without a
--                              caption; the user's reply to it becomes the content
-- item_media keeps the Telegram file_id of each photo or video, in the order of the
-- user's messages (message_id): Belka can send them again without storing the files.
ALTER TABLE items
    ADD COLUMN forward_from text,
    ADD COLUMN forward_url text,
    ADD COLUMN media_group_id text,
    ADD COLUMN caption_prompt_id integer;
CREATE UNIQUE INDEX ON items (user_id, media_group_id) WHERE media_group_id IS NOT NULL;
CREATE UNIQUE INDEX ON items (user_id, caption_prompt_id) WHERE caption_prompt_id IS NOT NULL;
ALTER TABLE items DROP CONSTRAINT items_source_check;
ALTER TABLE items ADD CONSTRAINT items_source_check CHECK (source IN ('text', 'voice', 'google', 'media'));

CREATE TABLE item_media (
    item_id    uuid    NOT NULL,
    user_id    uuid    NOT NULL,
    message_id integer NOT NULL,
    kind       text    NOT NULL CHECK (kind IN ('photo', 'video')),
    file_id    text    NOT NULL,
    PRIMARY KEY (item_id, message_id),
    FOREIGN KEY (item_id, user_id) REFERENCES items (id, user_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE item_media;
DELETE FROM items WHERE source = 'media';
ALTER TABLE items DROP CONSTRAINT items_source_check;
ALTER TABLE items ADD CONSTRAINT items_source_check CHECK (source IN ('text', 'voice', 'google'));
ALTER TABLE items
    DROP COLUMN forward_from,
    DROP COLUMN forward_url,
    DROP COLUMN media_group_id,
    DROP COLUMN caption_prompt_id;
