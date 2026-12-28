-- When each task last changed, so that the month's spending can be added up
-- without reading every task ever stored. A trigger keeps it, so that a server
-- that does not know the column keeps it too.
ALTER TABLE tasks ADD COLUMN changed_at timestamptz NOT NULL DEFAULT clock_timestamp();
CREATE INDEX tasks_by_change ON tasks (changed_at);

CREATE FUNCTION task_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.changed_at := clock_timestamp();
    RETURN NEW;
END
$$;

CREATE TRIGGER task_changed BEFORE UPDATE ON tasks FOR EACH ROW EXECUTE FUNCTION task_changed();
