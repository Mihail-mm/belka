-- +goose Up
-- Replace Telegram's temporary file ID with our own short-lived R2 object key.
-- +goose StatementBegin
DO $$
DECLARE constraint_name text;
BEGIN
    FOR constraint_name IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = 'items'::regclass
          AND contype = 'c'
          AND pg_get_constraintdef(oid) LIKE '%voice_file_id%'
    LOOP
        EXECUTE format('ALTER TABLE items DROP CONSTRAINT %I', constraint_name);
    END LOOP;
END $$;
-- +goose StatementEnd

ALTER TABLE items DROP COLUMN IF EXISTS voice_file_id;
ALTER TABLE items
    ADD COLUMN voice_object_key text,
    ADD COLUMN voice_chat_id bigint,
    ADD COLUMN voice_message_id integer,
    ADD COLUMN transcription_attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN transcription_retry_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN transcription_started_at timestamptz,
    ADD COLUMN voice_notified_at timestamptz;

ALTER TABLE items DROP CONSTRAINT IF EXISTS items_transcription_check;
ALTER TABLE items ADD CONSTRAINT items_transcription_check
    CHECK (transcription IN ('none', 'pending', 'processing', 'done', 'failed'));
ALTER TABLE items ADD CONSTRAINT items_voice_pending_object_check
    CHECK (source <> 'voice' OR transcription NOT IN ('pending', 'processing') OR voice_object_key IS NOT NULL);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM items WHERE source = 'voice') THEN
        RAISE EXCEPTION 'cannot downgrade voice transcription migration while voice items exist';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE items DROP CONSTRAINT IF EXISTS items_voice_pending_object_check;
ALTER TABLE items DROP CONSTRAINT IF EXISTS items_transcription_check;
ALTER TABLE items ADD CONSTRAINT items_transcription_check
    CHECK (transcription IN ('none', 'pending', 'done', 'failed'));
ALTER TABLE items
    DROP COLUMN IF EXISTS voice_object_key,
    DROP COLUMN IF EXISTS voice_chat_id,
    DROP COLUMN IF EXISTS voice_message_id,
    DROP COLUMN IF EXISTS transcription_attempts,
    DROP COLUMN IF EXISTS transcription_retry_at,
    DROP COLUMN IF EXISTS transcription_started_at,
    DROP COLUMN IF EXISTS voice_notified_at,
    ADD COLUMN voice_file_id text;
ALTER TABLE items ADD CONSTRAINT items_voice_file_id_check CHECK (source = 'text' OR voice_file_id IS NOT NULL);
