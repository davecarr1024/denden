-- The locked claim checks the corresponding attempts on the task itself.
ALTER TABLE tasks ADD COLUMN plan_wait jsonb;

-- A registration is evidence of recent availability, never a lease.
CREATE TABLE implementations (
    contract text NOT NULL,
    contract_version integer NOT NULL,
    plan text NOT NULL,
    implementation text NOT NULL,
    version text NOT NULL,
    cost bigint NOT NULL,
    seen_at timestamptz NOT NULL,
    PRIMARY KEY (contract, contract_version, plan, implementation, version)
);
