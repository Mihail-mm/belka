-- +goose Up
-- The morning agenda (today's calendar, overdue items, answers expected) and the evening
-- one (what was done today, tomorrow's calendar): two more rituals, like the daily review.
ALTER TABLE user_settings
    ADD COLUMN morning_agenda_enabled boolean NOT NULL DEFAULT true,
    ADD COLUMN morning_agenda_time    time    NOT NULL DEFAULT '08:00',
    ADD COLUMN evening_agenda_enabled boolean NOT NULL DEFAULT true,
    ADD COLUMN evening_agenda_time    time    NOT NULL DEFAULT '21:00';

ALTER TABLE reminders
    DROP CONSTRAINT reminders_kind_check,
    ADD CONSTRAINT reminders_kind_check CHECK (kind IN (
        'item_due', 'waiting_followup', 'daily_review', 'weekly_review', 'morning_agenda', 'evening_agenda'));

-- Existing users get their first occurrences (rituals.Reschedule does this for new users).
INSERT INTO reminders (id, user_id, kind, fire_at)
SELECT gen_random_uuid(), u.id, a.kind,
       (l.today + CASE WHEN l.now_time < a.at THEN 0 ELSE 1 END + a.at) AT TIME ZONE u.timezone
FROM users u
JOIN user_settings s ON s.user_id = u.id
CROSS JOIN LATERAL (VALUES ('morning_agenda', s.morning_agenda_time),
                           ('evening_agenda', s.evening_agenda_time)) a(kind, at)
CROSS JOIN LATERAL (SELECT (now() AT TIME ZONE u.timezone)::date AS today,
                           (now() AT TIME ZONE u.timezone)::time AS now_time) l
WHERE u.bot_blocked_at IS NULL;

-- +goose Down
DELETE FROM reminders WHERE kind IN ('morning_agenda', 'evening_agenda');
ALTER TABLE reminders
    DROP CONSTRAINT reminders_kind_check,
    ADD CONSTRAINT reminders_kind_check CHECK (kind IN ('item_due', 'waiting_followup', 'daily_review', 'weekly_review'));
ALTER TABLE user_settings
    DROP COLUMN morning_agenda_enabled,
    DROP COLUMN morning_agenda_time,
    DROP COLUMN evening_agenda_enabled,
    DROP COLUMN evening_agenda_time;
