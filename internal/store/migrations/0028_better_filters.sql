-- Periods such as "last 7 days", of which SQL gets the first day and the one after the last. The
-- words are stored, and mean something else each day.
ALTER TABLE plotgres.question_parameters
    DROP CONSTRAINT question_parameters_type_check,
    ADD CONSTRAINT question_parameters_type_check
        CHECK (type IN ('text', 'integer', 'number', 'boolean', 'date', 'timestamp', 'uuid', 'period'));

ALTER TABLE plotgres.dashboard_filters
    DROP CONSTRAINT dashboard_filters_type_check,
    ADD CONSTRAINT dashboard_filters_type_check
        CHECK (type IN ('text', 'integer', 'number', 'boolean', 'date', 'timestamp', 'uuid', 'period'));

ALTER TABLE plotgres.connections
    ADD COLUMN first_weekday text NOT NULL DEFAULT 'monday' CHECK (first_weekday IN ('monday', 'saturday', 'sunday'));

-- The day in the time zone of the connection for which a result was asked, if it has periods. It
-- is shown only as long as they still mean the same.
ALTER TABLE plotgres.question_results ADD COLUMN asked_on date;

-- Several values at once, which SQL gets as one array.
ALTER TABLE plotgres.question_parameters
    ADD COLUMN multiple boolean NOT NULL DEFAULT false,
    ADD COLUMN default_values text[] CHECK (cardinality(default_values) BETWEEN 1 AND 1000 AND array_position(default_values, NULL) IS NULL),
    ADD CONSTRAINT question_parameters_multiple_check CHECK (CASE WHEN multiple THEN default_value IS NULL ELSE default_values IS NULL END);

ALTER TABLE plotgres.dashboard_filters
    ADD COLUMN multiple boolean NOT NULL DEFAULT false,
    ADD COLUMN default_values text[] CHECK (cardinality(default_values) BETWEEN 1 AND 1000 AND array_position(default_values, NULL) IS NULL),
    ADD CONSTRAINT dashboard_filters_multiple_check CHECK (CASE WHEN multiple THEN default_value IS NULL ELSE default_values IS NULL END);

ALTER TABLE plotgres.report_filters
    ADD COLUMN position integer NOT NULL DEFAULT 1 CHECK (position BETWEEN 1 AND 1000),
    DROP CONSTRAINT report_filters_pkey,
    ADD PRIMARY KEY (report_id, filter_id, position);

-- The values that people can choose for a parameter of a question or a filter of a dashboard:
-- written by hand, the values of a column, or the result of another question.
CREATE TABLE plotgres.choice_lists (
    id               uuid    PRIMARY KEY DEFAULT gen_random_uuid(),
    question_id      uuid,
    parameter_name   text,
    filter_id        uuid    REFERENCES plotgres.dashboard_filters ON DELETE CASCADE,
    source           text    NOT NULL CHECK (source IN ('values', 'column', 'question')),
    -- Whether other values are refused.
    only_listed      boolean NOT NULL,
    -- The database of a column, for a filter. A question has its own.
    connection_id    uuid    REFERENCES plotgres.connections ON DELETE SET NULL,
    schema_name      text    NOT NULL CHECK (octet_length(schema_name) <= 63),
    table_name       text    NOT NULL CHECK (octet_length(table_name) <= 63),
    -- Null once it was deleted. Then the list is empty until somebody chooses another one.
    list_question_id uuid    REFERENCES plotgres.questions ON DELETE SET NULL,
    value_column     text    NOT NULL CHECK (octet_length(value_column) <= 63),
    label_column     text    NOT NULL CHECK (octet_length(label_column) <= 63),
    UNIQUE (question_id, parameter_name),
    UNIQUE (filter_id),
    CHECK ((filter_id IS NULL) = (question_id IS NOT NULL) AND (question_id IS NULL) = (parameter_name IS NULL)),
    FOREIGN KEY (question_id, parameter_name) REFERENCES plotgres.question_parameters (question_id, name) ON DELETE CASCADE
);

CREATE INDEX choice_lists_connection_idx ON plotgres.choice_lists (connection_id);
CREATE INDEX choice_lists_list_question_idx ON plotgres.choice_lists (list_question_id);

CREATE TABLE plotgres.choice_values (
    list_id  uuid    NOT NULL REFERENCES plotgres.choice_lists ON DELETE CASCADE,
    position integer NOT NULL CHECK (position BETWEEN 1 AND 1000),
    value    text    NOT NULL CHECK (char_length(value) <= 10000),
    label    text    NOT NULL CHECK (char_length(label) <= 200),
    PRIMARY KEY (list_id, position)
);

-- By the name of another parameter or filter, whose value narrows the list: as the value of a
-- column of the same table, or of a parameter of the question that gives the list.
CREATE TABLE plotgres.choice_dependencies (
    list_id    uuid    NOT NULL REFERENCES plotgres.choice_lists ON DELETE CASCADE,
    position   integer NOT NULL CHECK (position > 0),
    depends_on text    NOT NULL CHECK (char_length(depends_on) BETWEEN 1 AND 63),
    target     text    NOT NULL CHECK (octet_length(target) BETWEEN 1 AND 63),
    PRIMARY KEY (list_id, position),
    UNIQUE (list_id, depends_on)
);

-- A list shows all of its values, so whoever makes a public link has to allow it.
ALTER TABLE plotgres.share_links ADD COLUMN show_lists boolean NOT NULL DEFAULT false;

ALTER TABLE plotgres.builder_filters
    DROP CONSTRAINT builder_filters_operator_check,
    ADD CONSTRAINT builder_filters_operator_check
        CHECK (operator IN ('equals', 'not_equals', 'in', 'not_in', 'less', 'less_or_equal', 'greater', 'greater_or_equal', 'between', 'in_period',
            'contains', 'not_contains', 'starts_with', 'ends_with', 'includes', 'not_includes', 'is_empty', 'is_not_empty'));

-- The queries that read lists of values. People do not look for them in their own history, and they must not push
-- the others out of it.
ALTER TABLE plotgres.executions ADD COLUMN for_list boolean NOT NULL DEFAULT false;
CREATE INDEX executions_for_list_idx ON plotgres.executions (started_at) WHERE for_list;
