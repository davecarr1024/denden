-- The card of a case: the task that asks the owner what to do about it, how many
-- cards it has had, and what the owner chose.
ALTER TABLE troubles
    ADD COLUMN card    text    NOT NULL DEFAULT '',
    ADD COLUMN rounds  integer NOT NULL DEFAULT 0,
    ADD COLUMN handled text    NOT NULL DEFAULT '';
