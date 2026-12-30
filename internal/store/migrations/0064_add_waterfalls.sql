-- A waterfall has its steps in x_column and one series, and no groups.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    DROP CONSTRAINT visualizations_groups_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter', 'kpi', 'pivot', 'map', 'cohort', 'funnel', 'gauge', 'boxplot', 'histogram', 'waterfall', 'regions')),
    ADD CONSTRAINT visualizations_groups_check CHECK (group_column IS NULL OR type NOT IN ('funnel', 'boxplot', 'waterfall', 'regions'));
