-- What a question or a dashboard was before each change, so that it can be compared and restored. What it is
-- now is only in its own tables.
--
-- The content is one document, which the program writes and reads only as a whole: it is the only column of this
-- kind. The database never looks into it. See docs/adr/0039-versions.md.
CREATE TABLE plotgres.question_versions (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    question_id      uuid        NOT NULL REFERENCES plotgres.questions ON DELETE CASCADE,
    version          integer     NOT NULL CHECK (version > 0),
    content          json        NOT NULL,
    -- Of that version. Who may not write such a question there does not see it. Without a foreign key,
    -- because the connection can be deleted, and then nobody sees it any more.
    connection_id    uuid        NOT NULL,
    -- The owner, if it was in their personal folder when it was replaced. It stays theirs, whoever owns the question later.
    private_to       uuid        REFERENCES plotgres.users,
    saved_at         timestamptz NOT NULL,
    -- Null if nobody knows.
    saved_by         uuid        REFERENCES plotgres.users,
    saved_with_token boolean     NOT NULL,
    restored_from    integer     CHECK (restored_from > 0),
    -- Its age counts from here: what was right until yesterday is not old.
    replaced_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (question_id, version)
);
CREATE INDEX question_versions_replaced_at_idx ON plotgres.question_versions (replaced_at);

CREATE TABLE plotgres.dashboard_versions (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    dashboard_id     uuid        NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    version          integer     NOT NULL CHECK (version > 0),
    content          json        NOT NULL,
    private_to       uuid        REFERENCES plotgres.users,
    saved_at         timestamptz NOT NULL,
    saved_by         uuid        REFERENCES plotgres.users,
    saved_with_token boolean     NOT NULL,
    restored_from    integer     CHECK (restored_from > 0),
    replaced_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (dashboard_id, version)
);
CREATE INDEX dashboard_versions_replaced_at_idx ON plotgres.dashboard_versions (replaced_at);

-- The version that the present one repeats, if it was restored.
ALTER TABLE plotgres.questions ADD COLUMN restored_from integer CHECK (restored_from > 0);
ALTER TABLE plotgres.dashboards ADD COLUMN restored_from integer CHECK (restored_from > 0);
