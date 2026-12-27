-- Values derived under a contract. A row changes only once: when it is retired.
CREATE TABLE views (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    contract text NOT NULL,
    contract_version integer NOT NULL,
    fingerprint bytea NOT NULL,
    input_type text NOT NULL,
    input bytea NOT NULL,
    value_type text NOT NULL,
    value bytea NOT NULL,
    implementation text NOT NULL,
    implementation_version text NOT NULL,
    stored_at timestamptz NOT NULL DEFAULT now(),
    retired_at timestamptz,
    retired_reason text,
    CHECK ((retired_at IS NULL) = (retired_reason IS NULL))
);

-- At most one view of a fingerprint can be reused at a time.
CREATE UNIQUE INDEX reusable_views ON views (fingerprint) WHERE retired_at IS NULL;
CREATE INDEX views_by_fingerprint ON views (fingerprint);
CREATE INDEX views_by_contract ON views (contract, id);
