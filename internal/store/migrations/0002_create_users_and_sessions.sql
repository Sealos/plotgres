-- The "C" collation makes lower() and the unique index independent of the
-- database's locale and of operating system upgrades. It folds ASCII only.
CREATE TABLE plotgres.users (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text        COLLATE "C" NOT NULL UNIQUE
                              CHECK (email = lower(email)
                                     AND email ~ '^[^[:space:]@]+@[^[:space:]@]+$'
                                     AND char_length(email) <= 254),
    name          text        NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 100),
    password_hash text        NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    role          text        NOT NULL CHECK (role IN ('administrator', 'editor', 'viewer')),
    active        boolean     NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE plotgres.sessions (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash   bytea       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    user_id      uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL CHECK (expires_at > created_at)
);

CREATE INDEX sessions_user_id_idx ON plotgres.sessions (user_id);

-- The primary key can only be true, so there is never a second row.
CREATE TABLE plotgres.instance_settings (
    singleton        boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    setup_token_hash bytea   CHECK (octet_length(setup_token_hash) = 32)
);

INSERT INTO plotgres.instance_settings DEFAULT VALUES;
