-- A funnel has its steps in x_column, as a pie has its slices. A gauge is a single number, as a KPI card. Neither has groups.
-- A box plot has the names of its boxes in x_column, or a single box without one. A map of regions has its
-- countries there.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    DROP CONSTRAINT visualizations_columns_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter', 'kpi', 'pivot', 'map', 'cohort', 'funnel', 'gauge', 'boxplot', 'regions')),
    ADD CONSTRAINT visualizations_columns_check CHECK (
        CASE
            WHEN type IN ('table', 'kpi', 'cohort', 'gauge') THEN x_column IS NULL AND group_column IS NULL
            WHEN type = 'map' THEN (x_column IS NULL) = (latitude_column IS NOT NULL)
            WHEN type = 'boxplot' THEN true
            ELSE x_column IS NOT NULL
        END),
    ADD CONSTRAINT visualizations_groups_check CHECK (group_column IS NULL OR type NOT IN ('funnel', 'boxplot', 'regions'));

-- The parts of a gauge between its lowest and its highest value. Each one ends where the next one starts.
CREATE TABLE plotgres.visualization_ranges (
    question_id uuid     NOT NULL REFERENCES plotgres.visualizations ON DELETE CASCADE,
    position    smallint NOT NULL CHECK (position BETWEEN 1 AND 8),
    starts_at   double precision NOT NULL CHECK (starts_at NOT IN ('NaN', 'Infinity', '-Infinity')),
    label       text     NOT NULL CHECK (char_length(label) <= 100),
    -- As in visualization_column_colors.
    color       text     NOT NULL CHECK (color IN ('red', 'orange', 'green', 'blue', 'gray')),
    PRIMARY KEY (question_id, position)
);

-- A question about how the numbers of a field spread has the field here, and at most one column for the groups.
ALTER TABLE plotgres.builder_sources
    ADD COLUMN box_alias        text CHECK (octet_length(box_alias) BETWEEN 1 AND 63),
    ADD COLUMN box_column       text CHECK (octet_length(box_column) BETWEEN 1 AND 63),
    ADD COLUMN box_json_path    text[] CHECK (cardinality(box_json_path) BETWEEN 1 AND 10 AND array_position(box_json_path, NULL) IS NULL),
    ADD COLUMN box_json_type    text CHECK (box_json_type IN ('text', 'number', 'boolean', 'date', 'timestamp')),
    ADD COLUMN box_json_lenient boolean NOT NULL DEFAULT false,
    ADD COLUMN box_formula      text CHECK (octet_length(box_formula) BETWEEN 1 AND 63),
    ADD CONSTRAINT builder_sources_box_check CHECK (
        (box_alias IS NULL) = (box_column IS NULL)
        AND (box_json_path IS NULL) = (box_json_type IS NULL)
        AND (box_column IS NOT NULL OR box_json_path IS NULL)
        AND (NOT box_json_lenient OR box_json_path IS NOT NULL)
        AND num_nonnulls(box_column, box_formula) <= 1
        AND (cohort_period IS NULL OR num_nonnulls(box_column, box_formula) = 0));
