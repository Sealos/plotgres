-- Public links show a dashboard to people without an account, or one card of it. They are off
-- until an administrator allows them. The environment of the server can decide instead.
ALTER TABLE plotgres.instance_settings ADD COLUMN public_links_enabled boolean NOT NULL DEFAULT false;

-- The sites that may show a public link in a frame, as browsers write them. They become a part
-- of a header, so nothing that has a meaning there is possible, and no host that a content
-- security policy cannot name: an IPv6 address, or one with an underscore.
CREATE TABLE plotgres.embed_origins (
    origin   text    PRIMARY KEY CHECK (origin ~ '^https?://[a-z0-9.-]+(:[0-9]{1,5})?$' AND char_length(origin) <= 300),
    position integer NOT NULL CHECK (position > 0)
);

-- Nothing of such a connection is ever shown through a public link.
ALTER TABLE plotgres.connections ADD COLUMN forbid_public_links boolean NOT NULL DEFAULT false;

-- A link that is revoked is deleted. It goes with its dashboard, its card and whoever made it.
CREATE TABLE plotgres.share_links (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash   bytea       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    dashboard_id uuid        NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    -- Null for the whole dashboard.
    card_id      uuid,
    -- The person with whose access it runs.
    created_by   uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz CHECK (expires_at > created_at),
    FOREIGN KEY (card_id, dashboard_id) REFERENCES plotgres.cards (id, dashboard_id) ON DELETE CASCADE
);

CREATE INDEX share_links_dashboard_id_idx ON plotgres.share_links (dashboard_id);
CREATE INDEX share_links_card_idx ON plotgres.share_links (card_id, dashboard_id);
CREATE INDEX share_links_created_by_idx ON plotgres.share_links (created_by);
CREATE INDEX share_links_created_at_idx ON plotgres.share_links (created_at, id);
-- To delete those that ended.
CREATE INDEX share_links_expires_at_idx ON plotgres.share_links (expires_at) WHERE expires_at IS NOT NULL;

-- The public link through which a visitor ran it, with the access of user_id. It has no
-- foreign key: otherwise it would look like a query of that person once the link is gone.
--
-- Visitors can cause very many, so theirs have no SQL: it is that of this version of the question.
ALTER TABLE plotgres.executions
    ADD COLUMN share_link_id uuid,
    ADD COLUMN question_version integer CHECK (question_version > 0),
    ALTER COLUMN sql DROP NOT NULL,
    ADD CONSTRAINT executions_sql_check CHECK (sql IS NOT NULL OR share_link_id IS NOT NULL);

-- For the limit of how many of them are kept.
CREATE INDEX executions_share_link_idx ON plotgres.executions (started_at) WHERE share_link_id IS NOT NULL;
