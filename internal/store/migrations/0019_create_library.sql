-- Team folders hold questions and dashboards together. They only organise: who may see the data
-- of a question is decided by its connection.
CREATE TABLE plotgres.folders (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Null only for the one at the top, which always exists.
    parent_id  uuid        REFERENCES plotgres.folders ON DELETE RESTRICT,
    name       text        NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (parent_id <> id)
);

-- Its identifier is known to the program and to the defaults below.
INSERT INTO plotgres.folders (id, name) VALUES ('00000000-0000-4000-8000-000000000001', 'Team');

CREATE UNIQUE INDEX folders_top_key ON plotgres.folders ((true)) WHERE parent_id IS NULL;
CREATE UNIQUE INDEX folders_parent_id_name_key ON plotgres.folders (parent_id, lower(name));

-- What exists is shared, so it goes to the top. The default is for instances of the version
-- before, which can still write during an update. Null is the personal folder of the owner, which
-- nobody else but administrators can see. The owner is null while it is whoever created it.
ALTER TABLE plotgres.questions
    ADD COLUMN folder_id uuid DEFAULT '00000000-0000-4000-8000-000000000001' REFERENCES plotgres.folders ON DELETE RESTRICT,
    ADD COLUMN owner_id uuid REFERENCES plotgres.users,
    ADD CONSTRAINT questions_private_check CHECK (folder_id IS NOT NULL OR owner_id IS NOT NULL);
ALTER TABLE plotgres.dashboards
    ADD COLUMN folder_id uuid DEFAULT '00000000-0000-4000-8000-000000000001' REFERENCES plotgres.folders ON DELETE RESTRICT,
    ADD COLUMN owner_id uuid REFERENCES plotgres.users,
    ADD CONSTRAINT dashboards_private_check CHECK (folder_id IS NOT NULL OR owner_id IS NOT NULL);

CREATE INDEX questions_folder_id_idx ON plotgres.questions (folder_id);
CREATE INDEX dashboards_folder_id_idx ON plotgres.dashboards (folder_id);

-- A tag is only its name, in lower case, so it exists while something has it.
CREATE TABLE plotgres.question_tags (
    question_id uuid NOT NULL REFERENCES plotgres.questions ON DELETE CASCADE,
    name        text NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 50),
    PRIMARY KEY (question_id, name)
);
CREATE TABLE plotgres.dashboard_tags (
    dashboard_id uuid NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    name         text NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 50),
    PRIMARY KEY (dashboard_id, name)
);
CREATE INDEX question_tags_name_idx ON plotgres.question_tags (name);
CREATE INDEX dashboard_tags_name_idx ON plotgres.dashboard_tags (name);

-- Something in the archive counts as deleted everywhere, but can come back with all that belongs to
-- it. Who changed something last is null if nobody knows.
ALTER TABLE plotgres.questions
    ADD COLUMN updated_by uuid REFERENCES plotgres.users,
    ADD COLUMN archived_at timestamptz,
    ADD COLUMN archived_by uuid REFERENCES plotgres.users,
    ADD CONSTRAINT questions_archived_check CHECK ((archived_at IS NULL) = (archived_by IS NULL));
ALTER TABLE plotgres.dashboards
    ADD COLUMN updated_by uuid REFERENCES plotgres.users,
    ADD COLUMN archived_at timestamptz,
    ADD COLUMN archived_by uuid REFERENCES plotgres.users,
    ADD CONSTRAINT dashboards_archived_check CHECK ((archived_at IS NULL) = (archived_by IS NULL));

-- Set while what the schedule is about is in the archive. It is independent of a pause, so that a
-- schedule which was paused before is paused afterwards too.
ALTER TABLE plotgres.schedules ADD COLUMN suspended_at timestamptz;

CREATE TABLE plotgres.question_favourites (
    user_id     uuid NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    question_id uuid NOT NULL REFERENCES plotgres.questions ON DELETE CASCADE,
    PRIMARY KEY (user_id, question_id)
);
CREATE TABLE plotgres.dashboard_favourites (
    user_id      uuid NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    dashboard_id uuid NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    PRIMARY KEY (user_id, dashboard_id)
);
CREATE INDEX question_favourites_question_id_idx ON plotgres.question_favourites (question_id);
CREATE INDEX dashboard_favourites_dashboard_id_idx ON plotgres.dashboard_favourites (dashboard_id);

-- For the search. Punctuation becomes a space first, or PostgreSQL would take orders.total for the
-- name of a computer. internal/library/search.go does the same with what people look for. The SQL is
-- apart, because not everyone who finds a question may see it.
ALTER TABLE plotgres.questions
    ADD COLUMN search tsvector NOT NULL GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', regexp_replace(name, '[!-/:-@\[-`{-~]+', ' ', 'g')), 'A')
        || setweight(to_tsvector('simple', regexp_replace(description, '[!-/:-@\[-`{-~]+', ' ', 'g')), 'C')) STORED,
    ADD COLUMN sql_search tsvector NOT NULL GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', regexp_replace(coalesce(sql, ''), '[!-/:-@\[-`{-~]+', ' ', 'g')), 'D')) STORED;
ALTER TABLE plotgres.dashboards
    ADD COLUMN search tsvector NOT NULL GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', regexp_replace(name, '[!-/:-@\[-`{-~]+', ' ', 'g')), 'A')
        || setweight(to_tsvector('simple', regexp_replace(description, '[!-/:-@\[-`{-~]+', ' ', 'g')), 'C')) STORED;
