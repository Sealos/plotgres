-- The defaults are what questions had before: charts drawn from the rows as they
-- are, with values as PostgreSQL writes them.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    DROP CONSTRAINT visualizations_columns_check,
    -- The number that a KPI card compares its own with.
    ADD COLUMN compare_column text CHECK (char_length(compare_column) BETWEEN 1 AND 63),
    -- What becomes of several rows for the same place of a grouped chart or a pivot table.
    ADD COLUMN combine text NOT NULL DEFAULT 'none' CONSTRAINT visualizations_combine_check
        CHECK (combine IN ('none', 'sum', 'average', 'min', 'max')),
    ADD COLUMN show_totals boolean NOT NULL DEFAULT false,
    ADD COLUMN x_title text NOT NULL DEFAULT '' CHECK (char_length(x_title) <= 100),
    ADD COLUMN y_title text NOT NULL DEFAULT '' CHECK (char_length(y_title) <= 100),
    -- Null leaves the end of the axis to the values.
    ADD COLUMN y_min double precision,
    ADD COLUMN y_max double precision,
    ADD COLUMN number_style text NOT NULL DEFAULT 'auto' CONSTRAINT visualizations_number_style_check
        CHECK (number_style IN ('auto', 'plain', 'compact', 'percent')),
    ADD COLUMN decimals smallint CHECK (decimals BETWEEN 0 AND 10),
    ADD COLUMN number_prefix text NOT NULL DEFAULT '' CHECK (char_length(number_prefix) <= 20),
    ADD COLUMN number_suffix text NOT NULL DEFAULT '' CHECK (char_length(number_suffix) <= 20),
    ADD COLUMN date_style text NOT NULL DEFAULT 'auto' CONSTRAINT visualizations_date_style_check
        CHECK (date_style IN ('auto', 'iso', 'short', 'long', 'month', 'year')),
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter', 'kpi', 'pivot')),
    -- A table shows every column and a KPI card one number. Everything else has positions.
    ADD CONSTRAINT visualizations_columns_check CHECK (
        CASE WHEN type IN ('table', 'kpi') THEN x_column IS NULL AND group_column IS NULL ELSE x_column IS NOT NULL END),
    ADD CONSTRAINT visualizations_compare_check CHECK (compare_column IS NULL OR type = 'kpi'),
    ADD CONSTRAINT visualizations_axis_check CHECK (y_min < y_max);
