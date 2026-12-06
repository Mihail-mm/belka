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

ALTER TABLE items DROP CONSTRAINT items_open_next_has_context;
ALTER TABLE items ADD CONSTRAINT items_check1 CHECK (list <> 'next' OR context_id IS NOT NULL);
