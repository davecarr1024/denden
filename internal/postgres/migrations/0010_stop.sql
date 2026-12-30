-- Whether the owner has stopped Denden. While stopped, no work is handed out.
CREATE TABLE stop (
    only_one boolean PRIMARY KEY DEFAULT true CHECK (only_one),
    stopped boolean NOT NULL
);
INSERT INTO stop (stopped) VALUES (false);
