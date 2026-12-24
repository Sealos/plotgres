-- An installation of another product from which something was imported.
CREATE TABLE plotgres.import_sources (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    product          text        NOT NULL CHECK (product IN ('metabase', 'redash')),
    -- What the installation calls itself, or its address if it has no name of its own.
    instance         text        NOT NULL CHECK (char_length(instance) BETWEEN 1 AND 2000),
    address          text        NOT NULL CHECK (char_length(address) BETWEEN 1 AND 2000),
    last_imported_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (product, instance)
);

-- What became of the things there, so that another import finds them again. Without a target, somebody
-- deleted it here, and it does not come back by itself.
CREATE TABLE plotgres.imported_items (
    source_id     uuid    NOT NULL REFERENCES plotgres.import_sources ON DELETE CASCADE,
    kind          text    NOT NULL CHECK (kind IN ('connection', 'question', 'dashboard', 'card')),
    external_id   text    NOT NULL CHECK (char_length(external_id) BETWEEN 1 AND 200),
    connection_id uuid    REFERENCES plotgres.connections ON DELETE SET NULL,
    question_id   uuid    REFERENCES plotgres.questions ON DELETE SET NULL,
    dashboard_id  uuid    REFERENCES plotgres.dashboards ON DELETE SET NULL,
    card_id       uuid    REFERENCES plotgres.cards ON DELETE CASCADE,
    -- The one that the import wrote. With another one, somebody changed it here.
    version       integer,
    -- Of what was written, to see whether it changed there.
    content_hash  bytea,
    -- Whether the import made it private. If it still is, it was not shared yet.
    was_private   boolean NOT NULL DEFAULT false,
    -- Whether it was still there at the last import.
    present       boolean NOT NULL DEFAULT true,
    PRIMARY KEY (source_id, kind, external_id),
    CHECK (connection_id IS NULL OR kind = 'connection'),
    CHECK (question_id IS NULL OR kind = 'question'),
    CHECK (dashboard_id IS NULL OR kind = 'dashboard'),
    CHECK (card_id IS NULL OR kind = 'card'),
    CHECK ((version IS NOT NULL AND content_hash IS NOT NULL) = (kind IN ('question', 'dashboard')))
);

CREATE INDEX imported_items_connection_id_idx ON plotgres.imported_items (connection_id);
CREATE INDEX imported_items_question_id_idx ON plotgres.imported_items (question_id);
CREATE INDEX imported_items_dashboard_id_idx ON plotgres.imported_items (dashboard_id);
CREATE INDEX imported_items_card_id_idx ON plotgres.imported_items (card_id);
