-- A dashboard without tabs has none here, and its cards have none. With tabs, each card is on one of them.
CREATE TABLE plotgres.dashboard_tabs (
    id           uuid    PRIMARY KEY DEFAULT gen_random_uuid(),
    dashboard_id uuid    NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    name         text    NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 100),
    position     integer NOT NULL CHECK (position > 0),
    -- Deferred, so that two tabs can swap their names.
    CONSTRAINT dashboard_tabs_dashboard_id_name_key UNIQUE (dashboard_id, name) DEFERRABLE INITIALLY DEFERRED,
    -- For the foreign key below, which keeps a card from being on the tab of another dashboard.
    UNIQUE (id, dashboard_id)
);

-- Without an action, so that no card is lost with its tab by mistake.
ALTER TABLE plotgres.cards
    ADD COLUMN tab_id uuid,
    ADD CONSTRAINT cards_tab_fkey FOREIGN KEY (tab_id, dashboard_id) REFERENCES plotgres.dashboard_tabs (id, dashboard_id);

CREATE INDEX cards_tab_id_idx ON plotgres.cards (tab_id, dashboard_id);

-- How the body of a text is read. What was written before stays as it was: every character means only itself.
ALTER TABLE plotgres.cards ADD COLUMN format text CHECK (format IN ('markdown', 'plain'));
UPDATE plotgres.cards SET format = 'plain' WHERE kind = 'text';
ALTER TABLE plotgres.cards ADD CONSTRAINT cards_text_format_check CHECK ((kind = 'text') = (format IS NOT NULL));
