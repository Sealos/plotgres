-- A map has its places in x_column, or in a column with the latitude and one with the longitude. Its
-- group_column has the colours, and its series are what is shown of a place.
ALTER TABLE plotgres.visualizations
    DROP CONSTRAINT visualizations_type_check,
    DROP CONSTRAINT visualizations_columns_check,
    ADD COLUMN latitude_column text CHECK (char_length(latitude_column) BETWEEN 1 AND 63),
    ADD COLUMN longitude_column text CHECK (char_length(longitude_column) BETWEEN 1 AND 63),
    -- Numbers that decide how large points and how wide lines are.
    ADD COLUMN size_column text CHECK (char_length(size_column) BETWEEN 1 AND 63),
    ADD CONSTRAINT visualizations_type_check
        CHECK (type IN ('table', 'line', 'area', 'bar', 'pie', 'scatter', 'kpi', 'pivot', 'map')),
    ADD CONSTRAINT visualizations_columns_check CHECK (
        CASE
            WHEN type IN ('table', 'kpi') THEN x_column IS NULL AND group_column IS NULL
            WHEN type = 'map' THEN (x_column IS NULL) = (latitude_column IS NOT NULL)
            ELSE x_column IS NOT NULL
        END),
    ADD CONSTRAINT visualizations_map_check CHECK (
        (latitude_column IS NULL) = (longitude_column IS NULL)
        AND (type = 'map' OR (latitude_column IS NULL AND size_column IS NULL)));
