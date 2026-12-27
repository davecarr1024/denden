-- A tree is a root task and its descendants. Locking this row is how a server
-- gets the exclusive right to change anything in the tree.
CREATE TABLE trees (
    root text PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- The record holds the whole task. The other columns repeat what queries need.
CREATE TABLE tasks (
    id text PRIMARY KEY,
    root text NOT NULL REFERENCES trees,
    position bigint GENERATED ALWAYS AS IDENTITY,
    state integer NOT NULL,
    contract text NOT NULL,
    contract_version integer NOT NULL,
    human boolean NOT NULL,
    not_before timestamptz,
    deadline timestamptz,
    -- Whether only a server with another version of the contract can go on with it.
    stalled boolean NOT NULL,
    record bytea NOT NULL
);
CREATE INDEX tasks_by_root ON tasks (root);
CREATE INDEX tasks_by_state ON tasks (state, contract, position);

-- What happened, in order. Rows are never updated or deleted.
CREATE TABLE transitions (
    root text NOT NULL REFERENCES trees,
    number bigint GENERATED ALWAYS AS IDENTITY,
    record bytea NOT NULL,
    PRIMARY KEY (root, number)
);
