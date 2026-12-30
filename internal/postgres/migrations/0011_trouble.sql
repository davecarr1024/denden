-- What Denden has found to be wrong. A case is kept for a while after it is gone:
-- found_at tells one time that it happened from the next.
CREATE TABLE troubles (
    key      text PRIMARY KEY,
    title    text NOT NULL,
    task     text NOT NULL,
    found_at timestamptz NOT NULL,
    seen_at  timestamptz NOT NULL,
    -- What was already so at the very first look is shown and not told.
    quiet    boolean NOT NULL
);

-- How long each task that is owed has been waiting, as far as the looks saw.
CREATE TABLE trouble_waits (
    task    text PRIMARY KEY,
    since   timestamptz NOT NULL,
    seen_at timestamptz NOT NULL
);

-- When the last look that succeeded was.
CREATE TABLE trouble_looks (
    only_one boolean PRIMARY KEY DEFAULT true CHECK (only_one),
    at       timestamptz NOT NULL
);
