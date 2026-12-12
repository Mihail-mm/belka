-- +goose Up
-- Voice audio stays in Telegram: a file_id can be downloaded again at any time, so the
-- transcription worker fetches it when it runs. 00004 kept a copy in R2 instead; its voice
-- items (staging only, production never ran it) have no file_id and are dropped.
DELETE FROM items WHERE source = 'voice';
ALTER TABLE items DROP CONSTRAINT items_voice_pending_object_check;
ALTER TABLE items DROP CONSTRAINT items_transcription_check;
ALTER TABLE items ADD CONSTRAINT items_transcription_check
    CHECK (transcription IN ('none', 'pending', 'done', 'failed'));
ALTER TABLE items
    DROP COLUMN voice_object_key,
    DROP COLUMN voice_chat_id,
    DROP COLUMN voice_notified_at,
    ADD COLUMN voice_file_id text;
-- voice_message_id is the user's voice message; the transcript is sent as a reply to it.
ALTER TABLE items ADD CONSTRAINT items_voice_check
    CHECK (source = 'text' OR (voice_file_id IS NOT NULL AND voice_message_id IS NOT NULL));

-- +goose Down
DELETE FROM items WHERE source = 'voice';
ALTER TABLE items DROP CONSTRAINT items_voice_check;
ALTER TABLE items DROP CONSTRAINT items_transcription_check;
ALTER TABLE items ADD CONSTRAINT items_transcription_check
    CHECK (transcription IN ('none', 'pending', 'processing', 'done', 'failed'));
ALTER TABLE items
    DROP COLUMN voice_file_id,
    ADD COLUMN voice_object_key text,
    ADD COLUMN voice_chat_id bigint,
    ADD COLUMN voice_notified_at timestamptz;
ALTER TABLE items ADD CONSTRAINT items_voice_pending_object_check
    CHECK (source <> 'voice' OR transcription NOT IN ('pending', 'processing') OR voice_object_key IS NOT NULL);
