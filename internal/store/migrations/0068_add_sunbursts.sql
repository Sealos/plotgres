-- The rings of a sunburst are x_column, group_column and then these, from the middle outwards.
ALTER TABLE plotgres.visualizations
    ADD COLUMN level_columns text[] NOT NULL DEFAULT '{}',
    DROP CONSTRAINT visualizations_type_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'treemap', 'sunburst', 'scatter', 'kpi', 'pivot', 'map', 'cohort', 'funnel', 'gauge', 'boxplot', 'histogram', 'waterfall', 'sankey', 'regions')),
    ADD CONSTRAINT visualizations_levels_check CHECK (
        cardinality(level_columns) = 0
        OR type = 'sunburst' AND group_column IS NOT NULL AND cardinality(level_columns) <= 2 AND array_position(level_columns, NULL) IS NULL AND array_position(level_columns, '') IS NULL);
