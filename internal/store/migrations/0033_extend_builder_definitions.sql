-- Numbers that are made of others in the same row, filters that are joined with or, and groups of filters.
-- Questions that exist have none of them.
CREATE TABLE plotgres.builder_formulas (
    question_id uuid     NOT NULL REFERENCES plotgres.builder_sources ON DELETE CASCADE,
    position    smallint NOT NULL CHECK (position BETWEEN 1 AND 20),
    name        text     NOT NULL CHECK (octet_length(name) BETWEEN 1 AND 63),
    PRIMARY KEY (question_id, position),
    UNIQUE (question_id, name)
);

-- Each has a value of its own: a column, an earlier formula or a fixed number.
CREATE TABLE plotgres.builder_formula_operands (
    question_id      uuid     NOT NULL,
    formula_position smallint NOT NULL,
    position         smallint NOT NULL CHECK (position BETWEEN 1 AND 10),
    -- Between what comes before and this one, so the first one has none.
    operator         text     CONSTRAINT builder_formula_operands_operator_check CHECK (operator IN ('plus', 'minus', 'times', 'divide')),
    source_alias     text     CHECK (octet_length(source_alias) BETWEEN 1 AND 63),
    column_name      text     CHECK (octet_length(column_name) BETWEEN 1 AND 63),
    json_path        text[]   CHECK (cardinality(json_path) BETWEEN 1 AND 10 AND array_position(json_path, NULL) IS NULL),
    json_type        text     CHECK (json_type = 'number'),
    json_lenient     boolean  NOT NULL,
    formula_name     text,
    -- As it was typed, so that 1.50 stays 1.50.
    number           text     CHECK (number ~ '^-?[0-9]{1,30}(\.[0-9]{1,30})?$'),
    empty_as_zero    boolean  NOT NULL,
    PRIMARY KEY (question_id, formula_position, position),
    FOREIGN KEY (question_id, formula_position) REFERENCES plotgres.builder_formulas ON DELETE CASCADE,
    FOREIGN KEY (question_id, formula_name) REFERENCES plotgres.builder_formulas (question_id, name) ON DELETE CASCADE,
    CONSTRAINT builder_formula_operands_value_check CHECK (num_nonnulls(column_name, formula_name, number) = 1),
    CONSTRAINT builder_formula_operands_first_check CHECK ((position = 1) = (operator IS NULL)),
    CONSTRAINT builder_formula_operands_column_check CHECK ((source_alias IS NULL) = (column_name IS NULL)),
    CONSTRAINT builder_formula_operands_json_check CHECK (
        (json_path IS NULL) = (json_type IS NULL) AND (json_path IS NULL OR column_name IS NOT NULL) AND (NOT json_lenient OR json_path IS NOT NULL))
);

ALTER TABLE plotgres.builder_columns
    ADD COLUMN formula_name text,
    ADD CONSTRAINT builder_columns_formula_name_fkey FOREIGN KEY (question_id, formula_name) REFERENCES plotgres.builder_formulas (question_id, name) ON DELETE CASCADE,
    ADD CONSTRAINT builder_columns_formula_name_check CHECK (formula_name IS NULL OR column_name IS NULL),
    -- Only the number of rows needs neither a column nor a formula.
    DROP CONSTRAINT builder_columns_check2,
    ADD CONSTRAINT builder_columns_value_check CHECK (
        column_name IS NOT NULL OR (json_path IS NULL AND (formula_name IS NOT NULL OR (aggregate IS NOT NULL AND aggregate = 'count'))));

ALTER TABLE plotgres.builder_filters
    ALTER COLUMN source_alias DROP NOT NULL,
    ALTER COLUMN column_name DROP NOT NULL,
    ADD COLUMN formula_name text,
    -- Filters with the same number belong together.
    ADD COLUMN group_number smallint CHECK (group_number BETWEEN 1 AND 50),
    ADD CONSTRAINT builder_filters_formula_name_fkey FOREIGN KEY (question_id, formula_name) REFERENCES plotgres.builder_formulas (question_id, name) ON DELETE CASCADE,
    ADD CONSTRAINT builder_filters_value_check CHECK (
        num_nonnulls(column_name, formula_name) = 1 AND (source_alias IS NULL) = (column_name IS NULL) AND (json_path IS NULL OR column_name IS NOT NULL));

-- Whether one filter, or one group of them, is enough. Otherwise all have to match.
ALTER TABLE plotgres.builder_sources ADD COLUMN match_any boolean NOT NULL DEFAULT false;

-- A question can read another one in the place of a table. If that one is deleted for good, neither is left.
ALTER TABLE plotgres.builder_sources
    ALTER COLUMN schema_name DROP NOT NULL,
    ALTER COLUMN table_name DROP NOT NULL,
    ADD COLUMN source_question_id uuid REFERENCES plotgres.questions ON DELETE SET NULL,
    ADD CONSTRAINT builder_sources_source_check CHECK (
        (schema_name IS NULL) = (table_name IS NULL) AND (source_question_id IS NULL OR table_name IS NULL)),
    ADD CONSTRAINT builder_sources_itself_check CHECK (source_question_id <> question_id);
CREATE INDEX builder_sources_source_question_id_idx ON plotgres.builder_sources (source_question_id) WHERE source_question_id IS NOT NULL;
