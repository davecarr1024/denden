-- What Denden has found to be wrong. A case is kept for a while after it is gone:
-- found_at tells one time that it happened from the next, and since is when it
-- was last found anew.
CREATE TABLE troubles (
    key      text PRIMARY KEY,
    title    text NOT NULL,
    task     text NOT NULL,
    -- How long the state must last before it counts.
    hold     interval NOT NULL,
    found_at timestamptz NOT NULL,
    since    timestamptz NOT NULL,
    seen_at  timestamptz NOT NULL
);
