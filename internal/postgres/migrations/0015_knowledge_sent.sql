-- How the last sending of the copy of Knowledge went, which scripts/den.sh tells. There
-- is no row until Den has a place to send it.
CREATE TABLE knowledge_sent (
    only_one boolean PRIMARY KEY DEFAULT true CHECK (only_one),
    -- When a copy last arrived, if one did.
    at       timestamptz,
    -- Why the last one did not, or nothing.
    problem  text NOT NULL
);
