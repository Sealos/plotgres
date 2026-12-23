-- Messages to people. What they say is made when they are sent and never stored: a
-- link to choose a password would let everyone in who can read this table or a backup.
CREATE TABLE plotgres.deliveries (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    channel         text        NOT NULL CHECK (channel IN ('email')),
    kind            text        NOT NULL CHECK (kind IN ('invitation', 'password_reset', 'password_forgotten')),
    -- Whom the message is about.
    user_id         uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    -- The address at the time of the request. It is not sent if the user has another by then.
    recipient       text        NOT NULL CHECK (recipient <> ''),
    status          text        NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'failed', 'cancelled')),
    attempts        integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    -- An instance is sending it now, or stopped while it did.
    sending         boolean     NOT NULL DEFAULT false,
    -- While an instance sends it, when another one may try.
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    -- After this nobody waits for it any more.
    expires_at      timestamptz NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz,
    -- Why the last attempt failed, for administrators.
    error           text,
    CHECK ((status = 'waiting') = (finished_at IS NULL)),
    CHECK (status = 'waiting' OR NOT sending),
    CHECK (status <> 'failed' OR error IS NOT NULL)
);

CREATE INDEX deliveries_waiting_idx ON plotgres.deliveries (channel, next_attempt_at) WHERE status = 'waiting';
CREATE INDEX deliveries_created_at_idx ON plotgres.deliveries (created_at, id);
CREATE INDEX deliveries_user_id_idx ON plotgres.deliveries (user_id, created_at, id);

-- Links for people who forgot their password. Unlike password_links, the password stays
-- until the link is used. They are apart, because everyone can ask for one, and nobody
-- must be able to end the link that an administrator gave to someone. For the same
-- reason a user can have several, which all end when one is used.
CREATE TABLE plotgres.password_reset_links (
    user_id    uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    token_hash bytea       PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    expires_at timestamptz NOT NULL
);

CREATE INDEX password_reset_links_user_id_idx ON plotgres.password_reset_links (user_id);
