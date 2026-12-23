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
