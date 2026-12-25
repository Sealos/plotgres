-- Content that is kept in files. ADR 55 has the reasons. The tables of the import from other products remember what became of
-- an item from outside, and the files are one more such place.
ALTER TABLE plotgres.import_sources
    DROP CONSTRAINT import_sources_product_check,
    ADD CONSTRAINT import_sources_product_check CHECK (product IN ('metabase', 'redash', 'files'));

ALTER TABLE plotgres.imported_items
    -- The file that has the item, for whoever wants to change it there. Only files have one.
    ADD COLUMN path      text CHECK (char_length(path) BETWEEN 1 AND 500),
    ADD COLUMN folder_id uuid REFERENCES plotgres.folders ON DELETE SET NULL,
    ADD COLUMN event_id  uuid REFERENCES plotgres.chart_events ON DELETE SET NULL,
    ADD COLUMN group_id  uuid REFERENCES plotgres.people_groups ON DELETE SET NULL,
    ADD COLUMN user_id   uuid REFERENCES plotgres.users ON DELETE SET NULL,
    DROP CONSTRAINT imported_items_kind_check,
    ADD CONSTRAINT imported_items_kind_check CHECK (kind IN ('connection', 'question', 'dashboard', 'card', 'filter', 'folder', 'event', 'group', 'user')),
    ADD CHECK (folder_id IS NULL OR kind = 'folder'),
    ADD CHECK (event_id IS NULL OR kind = 'event'),
    ADD CHECK (group_id IS NULL OR kind = 'group'),
    ADD CHECK (user_id IS NULL OR kind = 'user');

CREATE INDEX imported_items_folder_id_idx ON plotgres.imported_items (folder_id);
CREATE INDEX imported_items_event_id_idx ON plotgres.imported_items (event_id);
CREATE INDEX imported_items_group_id_idx ON plotgres.imported_items (group_id);
CREATE INDEX imported_items_user_id_idx ON plotgres.imported_items (user_id);

-- Where a file says that the server finds a secret of a connection. Never the secret itself.
CREATE TABLE plotgres.connection_secret_places (
    connection_id uuid NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    secret        text NOT NULL CHECK (secret IN ('password', 'client_key', 'ssh_key', 'ssh_key_passphrase', 'identity_key')),
    place         text NOT NULL CHECK (place IN ('env', 'file')),
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    PRIMARY KEY (connection_id, secret)
);

ALTER TABLE plotgres.api_token_scopes
    DROP CONSTRAINT api_token_scopes_scope_check,
    ADD CONSTRAINT api_token_scopes_scope_check CHECK (scope IN ('library:read', 'library:write', 'schema:read', 'sql:run', 'schedule:write',
        'files:write', 'admin:read', 'admin:write'));

-- An account that a file made. Its person cannot ask for a password until an administrator who is signed in has given them one or
-- invited them: otherwise a token could make an account for somebody of its choice, which outlives it.
ALTER TABLE plotgres.users ADD COLUMN needs_invitation boolean NOT NULL DEFAULT false;
