-- Questions that were built instead of written. Tables and columns are stored by their
-- names, because a dump that is restored keeps names and not OIDs.
ALTER TABLE plotgres.questions
    DROP CONSTRAINT questions_kind_check,
    ADD CONSTRAINT questions_kind_check CHECK (kind IN ('sql', 'builder'));

ALTER TABLE plotgres.executions
    DROP CONSTRAINT executions_kind_check,
    ADD CONSTRAINT executions_kind_check CHECK (kind IN ('sql', 'builder'));

-- The table that a question starts with. The other tables of a definition belong to it.
-- An alias names one use of a table in the question.
CREATE TABLE plotgres.builder_sources (
    question_id uuid    PRIMARY KEY REFERENCES plotgres.questions ON DELETE CASCADE,
    alias       text    NOT NULL CHECK (octet_length(alias) BETWEEN 1 AND 63),
    schema_name text    NOT NULL CHECK (octet_length(schema_name) BETWEEN 1 AND 63),
    table_name  text    NOT NULL CHECK (octet_length(table_name) BETWEEN 1 AND 63),
    -- Null leaves only the limit of the connection.
    row_limit   integer CHECK (row_limit BETWEEN 1 AND 1000000000)
);

CREATE TABLE plotgres.builder_joins (
    question_id uuid     NOT NULL REFERENCES plotgres.builder_sources ON DELETE CASCADE,
    position    smallint NOT NULL CHECK (position BETWEEN 1 AND 10),
    type        text     NOT NULL CONSTRAINT builder_joins_type_check CHECK (type IN ('inner', 'left')),
    left_alias  text     NOT NULL CHECK (octet_length(left_alias) BETWEEN 1 AND 63),
    alias       text     NOT NULL CHECK (octet_length(alias) BETWEEN 1 AND 63),
    schema_name text     NOT NULL CHECK (octet_length(schema_name) BETWEEN 1 AND 63),
    table_name  text     NOT NULL CHECK (octet_length(table_name) BETWEEN 1 AND 63),
    PRIMARY KEY (question_id, position),
    UNIQUE (question_id, alias)
);

-- Pairs of columns that must be equal.
CREATE TABLE plotgres.builder_join_columns (
    question_id   uuid     NOT NULL,
    join_position smallint NOT NULL,
    position      smallint NOT NULL CHECK (position BETWEEN 1 AND 32),
    left_column   text     NOT NULL CHECK (octet_length(left_column) BETWEEN 1 AND 63),
    right_column  text     NOT NULL CHECK (octet_length(right_column) BETWEEN 1 AND 63),
    PRIMARY KEY (question_id, join_position, position),
    FOREIGN KEY (question_id, join_position) REFERENCES plotgres.builder_joins ON DELETE CASCADE
);

CREATE TABLE plotgres.builder_columns (
    question_id     uuid     NOT NULL REFERENCES plotgres.builder_sources ON DELETE CASCADE,
    position        smallint NOT NULL CHECK (position BETWEEN 1 AND 50),
    -- Both are null to count rows.
    source_alias    text     CHECK (octet_length(source_alias) BETWEEN 1 AND 63),
    column_name     text     CHECK (octet_length(column_name) BETWEEN 1 AND 63),
    -- The keys that lead to a value inside a json or jsonb column, and how it is read.
    json_path       text[]   CHECK (cardinality(json_path) BETWEEN 1 AND 10 AND array_position(json_path, NULL) IS NULL),
    json_type       text     CONSTRAINT builder_columns_json_type_check
                             CHECK (json_type IN ('text', 'number', 'boolean', 'date', 'timestamp')),
    time_bucket     text     CONSTRAINT builder_columns_time_bucket_check
                             CHECK (time_bucket IN ('hour', 'day', 'week', 'month', 'quarter', 'year')),
    aggregate       text     CONSTRAINT builder_columns_aggregate_check
                             CHECK (aggregate IN ('count', 'count_distinct', 'sum', 'average', 'minimum', 'maximum')),
    window_function text     CONSTRAINT builder_columns_window_function_check
                             CHECK (window_function IN ('running_total', 'change', 'percent_of_total')),
    -- Null gives the name that the server makes.
    label           text     CHECK (octet_length(label) BETWEEN 1 AND 63),
    PRIMARY KEY (question_id, position),
    CHECK ((source_alias IS NULL) = (column_name IS NULL)),
    CHECK ((json_path IS NULL) = (json_type IS NULL)),
    CHECK (column_name IS NOT NULL OR (json_path IS NULL AND aggregate IS NOT NULL AND aggregate = 'count')),
    CHECK (time_bucket IS NULL OR aggregate IS NULL),
    CHECK (window_function IS NULL OR aggregate IS NOT NULL)
);

CREATE TABLE plotgres.builder_filters (
    question_id    uuid     NOT NULL REFERENCES plotgres.builder_sources ON DELETE CASCADE,
    position       smallint NOT NULL CHECK (position BETWEEN 1 AND 50),
    source_alias   text     NOT NULL CHECK (octet_length(source_alias) BETWEEN 1 AND 63),
    column_name    text     NOT NULL CHECK (octet_length(column_name) BETWEEN 1 AND 63),
    json_path      text[]   CHECK (cardinality(json_path) BETWEEN 1 AND 10 AND array_position(json_path, NULL) IS NULL),
    json_type      text     CONSTRAINT builder_filters_json_type_check
                            CHECK (json_type IN ('text', 'number', 'boolean', 'date', 'timestamp')),
    operator       text     NOT NULL CONSTRAINT builder_filters_operator_check
                            CHECK (operator IN ('equals', 'not_equals', 'in', 'not_in', 'less', 'less_or_equal', 'greater',
                                'greater_or_equal', 'between', 'contains', 'not_contains', 'starts_with', 'ends_with',
                                'includes', 'not_includes', 'is_empty', 'is_not_empty')),
    -- Gives the value instead of an operand.
    parameter_name text,
    PRIMARY KEY (question_id, position),
    FOREIGN KEY (question_id, parameter_name) REFERENCES plotgres.question_parameters (question_id, name) ON DELETE CASCADE,
    CHECK ((json_path IS NULL) = (json_type IS NULL))
);

CREATE TABLE plotgres.builder_filter_operands (
    question_id     uuid     NOT NULL,
    filter_position smallint NOT NULL,
    position        smallint NOT NULL CHECK (position BETWEEN 1 AND 1000),
    value           text     NOT NULL CHECK (octet_length(value) <= 10000),
    PRIMARY KEY (question_id, filter_position, position),
    FOREIGN KEY (question_id, filter_position) REFERENCES plotgres.builder_filters ON DELETE CASCADE
);

CREATE TABLE plotgres.builder_sorts (
    question_id     uuid     NOT NULL,
    position        smallint NOT NULL CHECK (position BETWEEN 1 AND 50),
    column_position smallint NOT NULL,
    descending      boolean  NOT NULL,
    PRIMARY KEY (question_id, position),
    UNIQUE (question_id, column_position),
    FOREIGN KEY (question_id, column_position) REFERENCES plotgres.builder_columns ON DELETE CASCADE
);
