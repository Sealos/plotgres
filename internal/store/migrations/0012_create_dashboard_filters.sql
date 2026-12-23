-- An input for the whole dashboard. Addresses have its name.
CREATE TABLE plotgres.dashboard_filters (
    id            uuid    PRIMARY KEY DEFAULT gen_random_uuid(),
    dashboard_id  uuid    NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    name          text    NOT NULL CHECK (name ~ '^[A-Za-z_][A-Za-z0-9_]*$' AND char_length(name) <= 63),
    position      integer NOT NULL CHECK (position > 0),
    label         text    NOT NULL CHECK (char_length(label) <= 200),
    type          text    NOT NULL CONSTRAINT dashboard_filters_type_check
                          CHECK (type IN ('text', 'integer', 'number', 'boolean', 'date', 'timestamp', 'uuid')),
    default_value text    CHECK (char_length(default_value) BETWEEN 1 AND 10000),
    -- Deferred, so that two filters can swap their names.
    CONSTRAINT dashboard_filters_dashboard_id_name_key UNIQUE (dashboard_id, name) DEFERRABLE INITIALLY DEFERRED,
    UNIQUE (id, dashboard_id)
);

-- Like the key above, for the foreign keys below, which keep a card from having the filter of another dashboard.
ALTER TABLE plotgres.cards ADD CONSTRAINT cards_id_dashboard_id_key UNIQUE (id, dashboard_id);

-- Which filter gives a parameter of a card its value. The parameter is only a name: the
-- question can change and lose it, and the card then says so.
CREATE TABLE plotgres.filter_mappings (
    card_id        uuid NOT NULL,
    parameter_name text NOT NULL CHECK (parameter_name ~ '^[A-Za-z_][A-Za-z0-9_]*$' AND char_length(parameter_name) <= 63),
    dashboard_id   uuid NOT NULL,
    filter_id      uuid NOT NULL,
    PRIMARY KEY (card_id, parameter_name),
    FOREIGN KEY (card_id, dashboard_id) REFERENCES plotgres.cards (id, dashboard_id) ON DELETE CASCADE,
    FOREIGN KEY (filter_id, dashboard_id) REFERENCES plotgres.dashboard_filters (id, dashboard_id) ON DELETE CASCADE
);

CREATE INDEX filter_mappings_filter_idx ON plotgres.filter_mappings (filter_id, dashboard_id);
CREATE INDEX filter_mappings_dashboard_idx ON plotgres.filter_mappings (dashboard_id);
