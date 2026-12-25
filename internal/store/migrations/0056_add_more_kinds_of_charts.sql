-- A funnel has its steps in x_column, as a pie has its slices. A gauge is a single number, as a KPI card. Neither has groups.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    DROP CONSTRAINT visualizations_columns_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter', 'kpi', 'pivot', 'map', 'cohort', 'funnel', 'gauge')),
    ADD CONSTRAINT visualizations_columns_check CHECK (
        CASE
            WHEN type IN ('table', 'kpi', 'cohort', 'gauge') THEN x_column IS NULL AND group_column IS NULL
            WHEN type = 'map' THEN (x_column IS NULL) = (latitude_column IS NOT NULL)
            ELSE x_column IS NOT NULL
        END),
    ADD CONSTRAINT visualizations_groups_check CHECK (group_column IS NULL OR type NOT IN ('funnel'));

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
