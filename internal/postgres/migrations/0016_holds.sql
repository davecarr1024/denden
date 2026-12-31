-- The holds of requests, each of them a root task with all below it. While a request is
-- held, none of its tasks is handed out. A hold is lifted once and is never removed.
CREATE TABLE request_holds (
    number bigserial PRIMARY KEY,
    root text NOT NULL,
    by_whom text NOT NULL,
    at timestamptz NOT NULL,
    lifted_by text,
    lifted_at timestamptz
);
CREATE INDEX request_holds_of ON request_holds (root, number);
-- A request is held once at a time.
CREATE UNIQUE INDEX request_holds_now ON request_holds (root) WHERE lifted_at IS NULL;
