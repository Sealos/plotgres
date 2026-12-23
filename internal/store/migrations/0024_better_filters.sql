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
