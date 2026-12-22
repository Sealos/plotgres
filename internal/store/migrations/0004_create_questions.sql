-- The names of the constraints on kind and type are part of the schema: later
-- migrations replace them when there are more kinds of questions and charts.
CREATE TABLE plotgres.questions (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid        NOT NULL REFERENCES plotgres.connections ON DELETE RESTRICT,
    name          text        NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 200),
    description   text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 2000),
    kind          text        NOT NULL CONSTRAINT questions_kind_check CHECK (kind IN ('sql')),
    sql           text        CHECK (char_length(sql) BETWEEN 1 AND 100000),
    version       integer     NOT NULL DEFAULT 1 CHECK (version > 0),
    created_by    uuid        NOT NULL REFERENCES plotgres.users,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'sql') = (sql IS NOT NULL))
);

CREATE INDEX questions_connection_id_idx ON plotgres.questions (connection_id);

CREATE TABLE plotgres.question_parameters (
    question_id   uuid    NOT NULL REFERENCES plotgres.questions ON DELETE CASCADE,
    position      integer NOT NULL CHECK (position BETWEEN 1 AND 100),
    name          text    NOT NULL CHECK (name ~ '^[A-Za-z_][A-Za-z0-9_]*$' AND char_length(name) <= 63),
    label         text    NOT NULL CHECK (char_length(label) <= 200),
    type          text    NOT NULL CONSTRAINT question_parameters_type_check
                          CHECK (type IN ('text', 'integer', 'number', 'boolean', 'date', 'timestamp', 'uuid')),
    default_value text    CHECK (char_length(default_value) <= 10000),
    required      boolean NOT NULL,
    PRIMARY KEY (question_id, position),
    UNIQUE (question_id, name)
);

CREATE TABLE plotgres.visualizations (
    question_id  uuid    PRIMARY KEY REFERENCES plotgres.questions ON DELETE CASCADE,
    type         text    NOT NULL CONSTRAINT visualizations_type_check
                         CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter')),
    x_column     text    CHECK (char_length(x_column) BETWEEN 1 AND 63),
    group_column text    CHECK (char_length(group_column) BETWEEN 1 AND 63),
    stacked      boolean NOT NULL,
    show_legend  boolean NOT NULL,
    show_labels  boolean NOT NULL,
    -- Every chart has positions, and a table has no axes.
    CONSTRAINT visualizations_columns_check CHECK (
        CASE WHEN type = 'table' THEN x_column IS NULL AND group_column IS NULL ELSE x_column IS NOT NULL END),
    CONSTRAINT visualizations_stacked_check CHECK (NOT stacked OR type IN ('area', 'bar'))
);

CREATE TABLE plotgres.visualization_series (
    question_id uuid     NOT NULL REFERENCES plotgres.visualizations ON DELETE CASCADE,
    position    integer  NOT NULL CHECK (position BETWEEN 1 AND 50),
    column_name text     NOT NULL CHECK (char_length(column_name) BETWEEN 1 AND 63),
    label       text     NOT NULL CHECK (char_length(label) <= 200),
    -- A place in the palette. Null leaves the choice to the interface.
    color       smallint CHECK (color BETWEEN 1 AND 8),
    PRIMARY KEY (question_id, position)
);
