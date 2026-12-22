-- An input for the whole dashboard. Its name is its identity, because addresses have it.
CREATE TABLE plotgres.dashboard_filters (
    dashboard_id  uuid    NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    name          text    NOT NULL CHECK (name ~ '^[A-Za-z_][A-Za-z0-9_]*$' AND char_length(name) <= 63),
    position      integer NOT NULL CHECK (position > 0),
    label         text    NOT NULL CHECK (char_length(label) <= 200),
    type          text    NOT NULL CONSTRAINT dashboard_filters_type_check
                          CHECK (type IN ('text', 'integer', 'number', 'boolean', 'date', 'timestamp', 'uuid')),
    default_value text    CHECK (char_length(default_value) BETWEEN 1 AND 10000),
    PRIMARY KEY (dashboard_id, name)
);

-- For the foreign key below, which keeps a card from having the filter of another dashboard.
ALTER TABLE plotgres.cards ADD CONSTRAINT cards_id_dashboard_id_key UNIQUE (id, dashboard_id);

-- Which filter gives a parameter of a card its value. The parameter is only a name: the
-- question can change and lose it, and the card then says so.
CREATE TABLE plotgres.filter_mappings (
    card_id        uuid NOT NULL,
    parameter_name text NOT NULL CHECK (parameter_name ~ '^[A-Za-z_][A-Za-z0-9_]*$' AND char_length(parameter_name) <= 63),
    dashboard_id   uuid NOT NULL,
    filter_name    text NOT NULL,
    PRIMARY KEY (card_id, parameter_name),
    FOREIGN KEY (card_id, dashboard_id) REFERENCES plotgres.cards (id, dashboard_id) ON DELETE CASCADE,
    FOREIGN KEY (dashboard_id, filter_name) REFERENCES plotgres.dashboard_filters ON DELETE CASCADE
);

CREATE INDEX filter_mappings_filter_idx ON plotgres.filter_mappings (dashboard_id, filter_name);
