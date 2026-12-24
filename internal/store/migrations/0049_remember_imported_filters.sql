-- So that a filter which only got another name in the other product stays the same one here: embeds, reports and links in
-- tables refer to it.
ALTER TABLE plotgres.imported_items
    ADD COLUMN filter_id uuid REFERENCES plotgres.dashboard_filters ON DELETE CASCADE,
    DROP CONSTRAINT imported_items_kind_check,
    ADD CONSTRAINT imported_items_kind_check CHECK (kind IN ('connection', 'question', 'dashboard', 'card', 'filter')),
    ADD CHECK (filter_id IS NULL OR kind = 'filter');

CREATE INDEX imported_items_filter_id_idx ON plotgres.imported_items (filter_id);
