-- How a table shows the columns of a result, by their names: in this order, with another heading,
-- hidden, with a format, a link or colours. A column without a row here looks as it always did.
CREATE TABLE plotgres.visualization_columns (
    question_id       uuid     NOT NULL REFERENCES plotgres.visualizations ON DELETE CASCADE,
    position          integer  NOT NULL CHECK (position BETWEEN 1 AND 1664),
    column_name       text     NOT NULL CHECK (char_length(column_name) BETWEEN 1 AND 63),
    label             text     NOT NULL CHECK (char_length(label) <= 200),
    hidden            boolean  NOT NULL,
    -- In pixels. Null leaves it to the values.
    width             smallint CHECK (width BETWEEN 48 AND 1200),
    number_style      text     NOT NULL CHECK (number_style IN ('auto', 'plain', 'compact', 'percent')),
    decimals          smallint CHECK (decimals BETWEEN 0 AND 10),
    number_prefix     text     NOT NULL CHECK (char_length(number_prefix) <= 20),
    number_suffix     text     NOT NULL CHECK (char_length(number_suffix) <= 20),
    date_style        text     NOT NULL CHECK (date_style IN ('auto', 'iso', 'short', 'long', 'month', 'year')),
    link_kind         text     NOT NULL CHECK (link_kind IN ('none', 'url', 'dashboard')),
    -- An address with the names of columns in it, as in https://example.org/{{id}}. If it is empty, the
    -- value is the address.
    link_url          text     NOT NULL CHECK (char_length(link_url) <= 1000 AND (link_url = '' OR link_kind = 'url')),
    -- Null once the dashboard was deleted. Then there is no link until somebody chooses another one.
    link_dashboard_id uuid     REFERENCES plotgres.dashboards ON DELETE SET NULL,
    PRIMARY KEY (question_id, position),
    UNIQUE (question_id, column_name),
    CHECK (link_dashboard_id IS NULL OR link_kind = 'dashboard')
);

CREATE INDEX visualization_columns_dashboard_idx ON plotgres.visualization_columns (link_dashboard_id) WHERE link_dashboard_id IS NOT NULL;

-- Which filters of the dashboard get a value from the row, and from which of its columns.
CREATE TABLE plotgres.visualization_column_filters (
    question_id     uuid    NOT NULL,
    column_position integer NOT NULL,
    position        integer NOT NULL CHECK (position BETWEEN 1 AND 20),
    -- Null once the filter was deleted. The dashboard would show more than the link says, so there is no link then.
    filter_id       uuid    REFERENCES plotgres.dashboard_filters ON DELETE SET NULL,
    value_column    text    NOT NULL CHECK (char_length(value_column) BETWEEN 1 AND 63),
    PRIMARY KEY (question_id, column_position, position),
    FOREIGN KEY (question_id, column_position) REFERENCES plotgres.visualization_columns ON DELETE CASCADE
);

CREATE INDEX visualization_column_filters_filter_idx ON plotgres.visualization_column_filters (filter_id) WHERE filter_id IS NOT NULL;

-- The first rule that is true for a value decides its colour.
CREATE TABLE plotgres.visualization_column_colors (
    question_id     uuid    NOT NULL,
    column_position integer NOT NULL,
    position        integer NOT NULL CHECK (position BETWEEN 1 AND 20),
    operator        text    NOT NULL CHECK (operator IN ('equals', 'not_equals', 'less', 'less_or_equal', 'greater', 'greater_or_equal', 'contains', 'is_empty')),
    value           text    NOT NULL CHECK (char_length(value) <= 200),
    color           text    NOT NULL CHECK (color IN ('red', 'orange', 'green', 'blue', 'gray')),
    PRIMARY KEY (question_id, column_position, position),
    FOREIGN KEY (question_id, column_position) REFERENCES plotgres.visualization_columns ON DELETE CASCADE
);
