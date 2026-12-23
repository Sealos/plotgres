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
