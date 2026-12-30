-- Older tasks and contracts without a limit have no key. PostgreSQL allows
-- several NULLs in a unique index. State 2 is STATE_READY.
ALTER TABLE tasks ADD COLUMN open_key text;
CREATE UNIQUE INDEX tasks_one_open_question ON tasks (contract, open_key)
    WHERE human AND state = 2 AND open_key IS NOT NULL;
