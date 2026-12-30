-- What people did in Den, and who they were. Nothing here is changed or removed.
CREATE TABLE acts (
    number bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    who text NOT NULL,
    what text NOT NULL,
    subject text NOT NULL,
    at timestamptz NOT NULL
);
