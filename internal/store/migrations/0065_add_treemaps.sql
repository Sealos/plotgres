-- The areas of a treemap are named by x_column, and group_column can divide each of them.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'treemap', 'scatter', 'kpi', 'pivot', 'map', 'cohort', 'funnel', 'gauge', 'boxplot', 'histogram', 'waterfall', 'regions'));
