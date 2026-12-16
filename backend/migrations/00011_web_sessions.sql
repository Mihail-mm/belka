-- +goose Up
-- Sign-ins to the web board. Only the SHA-256 of the bearer token is kept, so a leaked
-- database does not leak usable tokens. telegram_id is where the board asks the bot to
-- send an item's media ("Open in Telegram").
CREATE TABLE web_sessions (
    token_hash  bytea       PRIMARY KEY,
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    telegram_id bigint      NOT NULL,
    expires_at  timestamptz NOT NULL
);
CREATE INDEX ON web_sessions (user_id);

-- +goose Down
DROP TABLE web_sessions;
