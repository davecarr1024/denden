-- The large values of tasks, cut into pieces and stored once each under their
-- SHA-256. A record names the pieces of a value in place of holding it. A piece
-- is never changed or removed.
CREATE TABLE pieces (
    hash bytea PRIMARY KEY,
    piece bytea NOT NULL
);
