-- A Sankey diagram goes from the names of x_column to those of group_column, so it needs both.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'treemap', 'scatter', 'kpi', 'pivot', 'map', 'cohort', 'funnel', 'gauge', 'boxplot', 'histogram', 'waterfall', 'sankey', 'regions')),
    ADD CONSTRAINT visualizations_flows_check CHECK (type <> 'sankey' OR group_column IS NOT NULL);
