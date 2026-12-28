-- The latest reading of how full each subscription plan is. The windows are a
-- list of {"name", "usedPercent", "resetsAt"}, stored together, so that one
-- reading replaces another as a whole.
CREATE TABLE plan_readings (
    plan         text PRIMARY KEY,
    read_at      timestamptz NOT NULL,
    stop_percent integer NOT NULL,
    windows      jsonb NOT NULL
);
