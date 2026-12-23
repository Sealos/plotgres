-- What the query builder learned: values of JSON that do not fit are left out, periods without
-- rows, groups by the values of a list, and more calculations over the result. Questions that
-- exist keep their SQL, so everything is off for them.
ALTER TABLE plotgres.builder_sources
    ADD COLUMN fill_periods boolean NOT NULL DEFAULT false;

ALTER TABLE plotgres.builder_columns
    ADD COLUMN json_lenient boolean NOT NULL DEFAULT false,
    ADD COLUMN each_element boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT builder_columns_json_lenient_check CHECK (NOT json_lenient OR json_path IS NOT NULL),
    ADD CONSTRAINT builder_columns_each_element_check
        CHECK (NOT each_element OR (column_name IS NOT NULL AND json_path IS NULL AND time_bucket IS NULL AND aggregate IS NULL)),
    DROP CONSTRAINT builder_columns_window_function_check,
    ADD CONSTRAINT builder_columns_window_function_check
        CHECK (window_function IN ('running_total', 'change', 'change_percent', 'percent_of_total', 'percent_of_period', 'rank'));

ALTER TABLE plotgres.builder_filters
    ADD COLUMN json_lenient boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT builder_filters_json_lenient_check CHECK (NOT json_lenient OR json_path IS NOT NULL);

-- Whether periods without rows are missing in a stored result, because there would be too many.
ALTER TABLE plotgres.question_results ADD COLUMN has_gaps boolean NOT NULL DEFAULT false;
