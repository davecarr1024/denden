-- The notes only proved that the platform works. They can go at once because
-- nobody has run a release that uses them.
DROP TABLE notes;

-- Every state an item has had. Rows are never updated or deleted.
CREATE TABLE versions (
    item text NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    type text NOT NULL,
    value bytea NOT NULL,
    source_uri text NOT NULL,
    source_revision text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (item, version)
);

-- Relationships belong to the version that stated them. The target is an item
-- name, which may not exist yet.
CREATE TABLE links (
    item text NOT NULL,
    version integer NOT NULL,
    relation text NOT NULL,
    target text NOT NULL,
    PRIMARY KEY (item, version, relation, target),
    FOREIGN KEY (item, version) REFERENCES versions
);
CREATE INDEX links_by_target ON links (target, relation);

-- The newest version of each item.
CREATE VIEW latest_versions AS
SELECT DISTINCT ON (item) * FROM versions ORDER BY item, version DESC;
