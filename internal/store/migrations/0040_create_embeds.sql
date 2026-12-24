-- Other sites show a dashboard to people without an account, each with their own rows. The server of the
-- site signs which values some filters have. It is off until an administrator allows it. The environment of
-- the server can decide instead.
ALTER TABLE plotgres.instance_settings ADD COLUMN embedding_enabled boolean NOT NULL DEFAULT false;

-- What such a server signs with. The secret has to be used for each check, so it is encrypted like the
-- password of a connection, and not a hash. A key that is deleted signs nothing any more.
CREATE TABLE plotgres.embed_keys (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text        NOT NULL CHECK (name ~ '\S' AND char_length(name) <= 200),
    ciphertext   bytea       NOT NULL,
    key_id       text        NOT NULL,
    -- Who made it. It stays when that person is gone.
    created_by   uuid        REFERENCES plotgres.users ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE INDEX embed_keys_created_by_idx ON plotgres.embed_keys (created_by);

-- A dashboard that other sites can show in this way.
CREATE TABLE plotgres.embeds (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    dashboard_id uuid        NOT NULL UNIQUE REFERENCES plotgres.dashboards ON DELETE CASCADE,
    -- The person with whose access it runs: whoever saved it last.
    created_by   uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX embeds_created_by_idx ON plotgres.embeds (created_by);

-- The filters that have a signed value, and those that visitors can change. All others keep their default
-- and are not shown.
CREATE TABLE plotgres.embed_filters (
    embed_id  uuid    NOT NULL REFERENCES plotgres.embeds ON DELETE CASCADE,
    is_signed boolean NOT NULL,
    -- What the token calls a signed one: the name that the filter had when it was chosen. So another name for
    -- the filter changes nothing for the other site.
    name      text    CHECK (char_length(name) BETWEEN 1 AND 63),
    -- Null once the filter was deleted. The row has to stay: the embed must stop then, and not go on
    -- with one signed value less.
    filter_id uuid    REFERENCES plotgres.dashboard_filters ON DELETE SET NULL,
    CHECK (is_signed = (name IS NOT NULL)),
    UNIQUE (embed_id, name),
    UNIQUE (embed_id, filter_id)
);

CREATE INDEX embed_filters_filter_id_idx ON plotgres.embed_filters (filter_id);

-- share_link_id is then that of the embed. So whatever counts, hides or deletes the queries of visitors
-- does so with these too.
ALTER TABLE plotgres.executions
    ADD COLUMN embedded boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT executions_embedded_check CHECK (NOT embedded OR share_link_id IS NOT NULL);
