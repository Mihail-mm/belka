-- +goose Up
-- A sign-in link in progress: the state Google sends back to the callback, single use.
-- One per user: a new link replaces the old one, so two links cannot connect twice.
CREATE TABLE google_oauth_states (
    state      text PRIMARY KEY,
    user_id    uuid NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

-- A connected Google account. The refresh token is sealed with AES-GCM (BELKA_TOKEN_KEY),
-- so a database dump alone does not give access to the user's calendar. id is new on
-- every connection: an old Disconnect button cannot disconnect a later connection.
CREATE TABLE google_accounts (
    user_id       uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    id            uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    refresh_token bytea NOT NULL,
    calendar_id   text NOT NULL CHECK (length(calendar_id) > 0),
    connected_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE google_accounts;
DROP TABLE google_oauth_states;
