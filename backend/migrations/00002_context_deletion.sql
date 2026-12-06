-- A context can be deleted once no open next action uses it: completed actions
-- keep their history but lose the reference (context_id becomes NULL).
-- Constraint names are the ones Postgres generated for 00001_init.sql.

-- +goose Up
ALTER TABLE items DROP CONSTRAINT items_check1; -- CHECK (list <> 'next' OR context_id IS NOT NULL)
ALTER TABLE items ADD CONSTRAINT items_open_next_has_context
    CHECK (list <> 'next' OR context_id IS NOT NULL OR completed_at IS NOT NULL);

ALTER TABLE items DROP CONSTRAINT items_context_id_user_id_fkey;
ALTER TABLE items ADD CONSTRAINT items_context_id_user_id_fkey
    FOREIGN KEY (context_id, user_id) REFERENCES contexts (id, user_id) ON DELETE SET NULL (context_id);

-- +goose Down
ALTER TABLE items DROP CONSTRAINT items_context_id_user_id_fkey;
ALTER TABLE items ADD CONSTRAINT items_context_id_user_id_fkey
    FOREIGN KEY (context_id, user_id) REFERENCES contexts (id, user_id);

-- The restored CHECK needs a context on every next action, but done ones may have
-- lost theirs: keep them under a "(deleted)" context per user instead of dropping history.
INSERT INTO contexts (id, user_id, name, position)
SELECT gen_random_uuid(), u.user_id, '(deleted)',
       coalesce((SELECT max(position) FROM contexts c WHERE c.user_id = u.user_id), 0) + 1
FROM (SELECT DISTINCT user_id FROM items WHERE list = 'next' AND context_id IS NULL) u
ON CONFLICT DO NOTHING; -- the user already has a context with this name: reuse it
UPDATE items i SET context_id = c.id
FROM contexts c
WHERE i.list = 'next' AND i.context_id IS NULL
  AND c.user_id = i.user_id AND lower(c.name) = '(deleted)';

ALTER TABLE items DROP CONSTRAINT items_open_next_has_context;
ALTER TABLE items ADD CONSTRAINT items_check1 CHECK (list <> 'next' OR context_id IS NOT NULL);
