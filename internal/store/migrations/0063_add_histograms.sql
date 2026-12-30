-- A histogram draws the columns bin_from, bin_to and value_count, so it names none.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    DROP CONSTRAINT visualizations_columns_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter', 'kpi', 'pivot', 'map', 'cohort', 'funnel', 'gauge', 'boxplot', 'histogram', 'regions')),
    ADD CONSTRAINT visualizations_columns_check CHECK (
        CASE
            WHEN type IN ('table', 'kpi', 'cohort', 'gauge', 'histogram') THEN x_column IS NULL AND group_column IS NULL
            WHEN type = 'map' THEN (x_column IS NULL) = (latitude_column IS NOT NULL)
            WHEN type = 'boxplot' THEN true
            ELSE x_column IS NOT NULL
        END);

-- A question about how often the numbers of a field occur has the field here, and no columns.
CREATE TABLE plotgres.builder_histograms (
    question_id  uuid PRIMARY KEY REFERENCES plotgres.builder_sources ON DELETE CASCADE,
    source_alias text CHECK (octet_length(source_alias) BETWEEN 1 AND 63),
    column_name  text CHECK (octet_length(column_name) BETWEEN 1 AND 63),
    json_path    text[] CHECK (cardinality(json_path) BETWEEN 1 AND 10 AND array_position(json_path, NULL) IS NULL),
    json_type    text CHECK (json_type IN ('text', 'number', 'boolean', 'date', 'timestamp')),
    json_lenient boolean NOT NULL,
    formula_name text CHECK (octet_length(formula_name) BETWEEN 1 AND 63),
    -- About how many groups there are, or how wide each one is. Without both, Plotgres decides.
    group_count  smallint CHECK (group_count BETWEEN 2 AND 200),
    group_width  double precision CHECK (group_width > 0 AND group_width < 'Infinity'),
    CHECK ((source_alias IS NULL) = (column_name IS NULL)),
    CHECK ((json_path IS NULL) = (json_type IS NULL)),
    CHECK (column_name IS NOT NULL OR json_path IS NULL),
    CHECK (NOT json_lenient OR json_path IS NOT NULL),
    CHECK (num_nonnulls(column_name, formula_name) = 1),
    CHECK (num_nonnulls(group_count, group_width) <= 1)
);
