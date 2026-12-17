-- +goose Up
-- What an event of the user's Google calendar carries besides its title and time, kept
-- on the item it was pulled into; NULL for items not pulled from Google.
--   google_meeting_url   the video call: the event's conference, or a Zoom/Meet/Teams link
--                        found in its location or description
--   google_location      the event's location as written in Google
--   google_description   the event's description as plain text
ALTER TABLE items
    ADD COLUMN google_meeting_url text,
    ADD COLUMN google_location text,
    ADD COLUMN google_description text;

-- +goose Down
ALTER TABLE items
    DROP COLUMN google_meeting_url,
    DROP COLUMN google_location,
    DROP COLUMN google_description;
