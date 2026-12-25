-- A funnel has its steps in x_column, as a pie has its slices, and no groups.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter', 'kpi', 'pivot', 'map', 'cohort', 'funnel')),
    ADD CONSTRAINT visualizations_groups_check CHECK (group_column IS NULL OR type NOT IN ('funnel'));
