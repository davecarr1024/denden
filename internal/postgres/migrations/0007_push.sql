-- Alerts to browsers about waiting decisions. What is sealed is encrypted with a
-- key that comes from the server's secret, which no backup of the database holds.

-- The key that signs what is sent to push services.
CREATE TABLE push_key (
    only_one boolean PRIMARY KEY DEFAULT true CHECK (only_one),
    sealed   bytea NOT NULL
);

-- A browser that asked for alerts. The id is a keyed hash of its endpoint.
CREATE TABLE push_subscriptions (
    id     bytea PRIMARY KEY,
    sealed bytea NOT NULL
);

-- What an alert says instead of naming a task.
CREATE TABLE push_decisions (
    task      text PRIMARY KEY,
    reference text NOT NULL UNIQUE
);

-- One alert to one browser. Until due_at, it belongs to the sender that claimed
-- it, or waits for another try.
CREATE TABLE push_deliveries (
    subscription bytea NOT NULL REFERENCES push_subscriptions ON DELETE CASCADE,
    task         text NOT NULL REFERENCES push_decisions,
    attempts     integer NOT NULL DEFAULT 0,
    due_at       timestamptz NOT NULL DEFAULT now(),
    claim        text,
    done         boolean NOT NULL DEFAULT false,
    PRIMARY KEY (subscription, task)
);
