-- Lists that people pasted, to use them like tables. The values are encrypted, and only Plotgres knows what is inside. SQL and
-- definitions refer to a list by its name, which therefore never changes.
CREATE TABLE plotgres.lists (
    id            uuid        PRIMARY KEY,
    connection_id uuid        NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    name          text        NOT NULL CHECK (name ~ '^[a-z_][a-z0-9_]{0,49}$'),
    -- Only the owner knows that a private one exists.
    is_private    boolean     NOT NULL,
    owner_id      uuid        NOT NULL REFERENCES plotgres.users,
    -- Increases when the list is replaced.
    version       integer     NOT NULL DEFAULT 1 CHECK (version > 0),
    row_count     integer     NOT NULL CHECK (row_count BETWEEN 1 AND 2000),
    key_id        text        NOT NULL,
    data          bytea       NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    updated_by    uuid        NOT NULL REFERENCES plotgres.users
);
-- PostgreSQL would try in vain to compress it.
ALTER TABLE plotgres.lists ALTER COLUMN data SET STORAGE EXTERNAL;
CREATE UNIQUE INDEX lists_shared_idx ON plotgres.lists (connection_id, name) WHERE NOT is_private;
CREATE UNIQUE INDEX lists_private_idx ON plotgres.lists (connection_id, name, owner_id) WHERE is_private;
CREATE INDEX lists_owner_id_idx ON plotgres.lists (owner_id);

-- The names that lists of the team had which are deleted. Questions can still have them, so not everybody may use them again for
-- the team. Whether a question has one is not looked at: that would tell people of questions that they cannot see.
CREATE TABLE plotgres.former_lists (
    connection_id uuid NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    name          text NOT NULL CHECK (name ~ '^[a-z_][a-z0-9_]{0,49}$'),
    PRIMARY KEY (connection_id, name)
);

CREATE TABLE plotgres.list_columns (
    list_id   uuid     NOT NULL REFERENCES plotgres.lists ON DELETE CASCADE,
    position  smallint NOT NULL CHECK (position BETWEEN 1 AND 20),
    name      text     NOT NULL CHECK (octet_length(name) BETWEEN 1 AND 63),
    type      text     NOT NULL CHECK (type IN ('text', 'integer', 'number', 'date', 'timestamp', 'boolean')),
    -- Whether no two rows have the same value.
    is_unique boolean  NOT NULL,
    PRIMARY KEY (list_id, position),
    UNIQUE (list_id, name)
);

-- The names of the lists that a question reads. Which list that is depends on who may see what now, so it is no foreign key.
CREATE TABLE plotgres.question_lists (
    question_id uuid NOT NULL REFERENCES plotgres.questions ON DELETE CASCADE,
    name        text NOT NULL,
    PRIMARY KEY (question_id, name)
);
CREATE INDEX question_lists_name_idx ON plotgres.question_lists (name);

-- A built question can join a list in the place of a table, and keep the rows whose value is in one of its columns.
ALTER TABLE plotgres.builder_joins
    ALTER COLUMN schema_name DROP NOT NULL,
    ALTER COLUMN table_name DROP NOT NULL,
    ADD COLUMN list_name text,
    ADD CONSTRAINT builder_joins_list_check CHECK (
        num_nonnulls(schema_name, table_name) = CASE WHEN list_name IS NULL THEN 2 ELSE 0 END);
ALTER TABLE plotgres.builder_filters
    ADD COLUMN list_name text,
    ADD COLUMN list_column text CHECK (octet_length(list_column) BETWEEN 1 AND 63),
    ADD CONSTRAINT builder_filters_list_check CHECK (
        (list_name IS NULL) = (list_column IS NULL) AND (list_name IS NULL OR (operator IN ('in', 'not_in') AND parameter_name IS NULL)));
