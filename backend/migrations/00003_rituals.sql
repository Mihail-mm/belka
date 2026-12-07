-- +goose Up
ALTER TABLE user_settings
    ADD COLUMN daily_review_enabled  boolean NOT NULL DEFAULT true,
    ADD COLUMN weekly_review_enabled boolean NOT NULL DEFAULT true;

-- Users registered before rituals existed get their first occurrences (rituals.Reschedule
-- does this for new users): the next local daily time, and the next local weekly day and time.
INSERT INTO reminders (id, user_id, kind, fire_at)
SELECT gen_random_uuid(), u.id, 'daily_review',
       (l.today + CASE WHEN l.now_time < s.daily_review_time THEN 0 ELSE 1 END
        + s.daily_review_time) AT TIME ZONE u.timezone
FROM users u
JOIN user_settings s ON s.user_id = u.id
CROSS JOIN LATERAL (SELECT (now() AT TIME ZONE u.timezone)::date AS today,
                           (now() AT TIME ZONE u.timezone)::time AS now_time) l
WHERE u.bot_blocked_at IS NULL;

INSERT INTO reminders (id, user_id, kind, fire_at)
SELECT gen_random_uuid(), u.id, 'weekly_review',
       (l.today + (s.weekly_review_dow - l.dow + 7) % 7
        + CASE WHEN s.weekly_review_dow = l.dow AND l.now_time >= s.weekly_review_time THEN 7 ELSE 0 END
        + s.weekly_review_time) AT TIME ZONE u.timezone
FROM users u
JOIN user_settings s ON s.user_id = u.id
CROSS JOIN LATERAL (SELECT (now() AT TIME ZONE u.timezone)::date AS today,
                           (now() AT TIME ZONE u.timezone)::time AS now_time,
                           extract(dow FROM now() AT TIME ZONE u.timezone)::int AS dow) l
WHERE u.bot_blocked_at IS NULL;

-- +goose Down
DELETE FROM reminders WHERE kind IN ('daily_review', 'weekly_review');
ALTER TABLE user_settings
    DROP COLUMN daily_review_enabled,
    DROP COLUMN weekly_review_enabled;
