-- The defaults are what charts had before: one axis, all series in the same form, and no goals.
ALTER TABLE plotgres.visualizations
    -- The second axis is on the right, for values with another unit. It is there if a series uses it.
    ADD COLUMN right_title text NOT NULL DEFAULT '' CHECK (char_length(right_title) <= 100),
    ADD COLUMN right_number_style text NOT NULL DEFAULT 'auto' CONSTRAINT visualizations_right_number_style_check
        CHECK (right_number_style IN ('auto', 'plain', 'compact', 'percent')),
    ADD COLUMN right_decimals smallint CHECK (right_decimals BETWEEN 0 AND 10),
    ADD COLUMN right_number_prefix text NOT NULL DEFAULT '' CHECK (char_length(right_number_prefix) <= 20),
    ADD COLUMN right_number_suffix text NOT NULL DEFAULT '' CHECK (char_length(right_number_suffix) <= 20),
    -- Colours the cells of a pivot table by their value.
    ADD COLUMN show_shading boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT visualizations_shading_check CHECK (NOT show_shading OR type = 'pivot');

ALTER TABLE plotgres.visualization_series
    -- Draws it as a line over the bars of the others.
    ADD COLUMN as_line boolean NOT NULL DEFAULT false,
    ADD COLUMN right_axis boolean NOT NULL DEFAULT false;

-- Goals and limits, as lines across the chart. Each is a number, or a column of the result with one for each place.
CREATE TABLE plotgres.visualization_goals (
    question_id uuid     NOT NULL REFERENCES plotgres.visualizations ON DELETE CASCADE,
    position    smallint NOT NULL CHECK (position BETWEEN 1 AND 4),
    -- Empty for "Goal", or for the name of the column.
    label       text     NOT NULL CHECK (char_length(label) <= 100),
    value       double precision CHECK (value NOT IN ('NaN', 'Infinity', '-Infinity')),
    column_name text     CHECK (char_length(column_name) BETWEEN 1 AND 63),
    right_axis  boolean  NOT NULL,
    PRIMARY KEY (question_id, position),
    CONSTRAINT visualization_goals_one_source_check CHECK (num_nonnulls(value, column_name) = 1)
);
