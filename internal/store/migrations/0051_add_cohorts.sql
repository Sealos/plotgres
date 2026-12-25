-- A question about who comes back has these in place of columns: who came, when, and how many weeks or months are shown.
ALTER TABLE plotgres.builder_sources
    ADD COLUMN cohort_who_alias   text CHECK (octet_length(cohort_who_alias) BETWEEN 1 AND 63),
    ADD COLUMN cohort_who_column  text CHECK (octet_length(cohort_who_column) BETWEEN 1 AND 63),
    ADD COLUMN cohort_time_alias  text CHECK (octet_length(cohort_time_alias) BETWEEN 1 AND 63),
    ADD COLUMN cohort_time_column text CHECK (octet_length(cohort_time_column) BETWEEN 1 AND 63),
    ADD COLUMN cohort_period      text CHECK (cohort_period IN ('week', 'month')),
    ADD COLUMN cohort_periods     smallint CHECK (cohort_periods BETWEEN 2 AND 60),
    ADD CONSTRAINT builder_sources_cohort_check CHECK (
        num_nonnulls(cohort_who_alias, cohort_who_column, cohort_time_alias, cohort_time_column, cohort_period, cohort_periods) IN (0, 6));

-- It is drawn as a table of its cohorts. As a KPI card, it has no positions: the names of its columns are always the same.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    DROP CONSTRAINT visualizations_columns_check,
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter', 'kpi', 'pivot', 'map', 'cohort')),
    ADD CONSTRAINT visualizations_columns_check CHECK (
        CASE
            WHEN type IN ('table', 'kpi', 'cohort') THEN x_column IS NULL AND group_column IS NULL
            WHEN type = 'map' THEN (x_column IS NULL) = (latitude_column IS NOT NULL)
            ELSE x_column IS NOT NULL
        END);
