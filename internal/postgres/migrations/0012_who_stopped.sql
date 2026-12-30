-- Each stop and start has a number, so that a signed start is for one stop only.
ALTER TABLE stop ADD COLUMN number bigint NOT NULL DEFAULT 0;

-- Who stopped and started Denden, and when. Nothing here is changed or removed.
CREATE TABLE stop_changes (
    number bigint PRIMARY KEY,
    stopped boolean NOT NULL,
    by_whom text NOT NULL,
    at timestamptz NOT NULL
);
INSERT INTO stop_changes (number, stopped, by_whom, at) SELECT number, stopped, '', now() FROM stop;
