CREATE TABLE plotgres.connections (
    id                        uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name                      text        NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 100),
    host                      text        NOT NULL CHECK (char_length(host) BETWEEN 1 AND 253),
    port                      integer     NOT NULL CHECK (port BETWEEN 1 AND 65535),
    database                  text        NOT NULL CHECK (database <> ''),
    username                  text        NOT NULL CHECK (username <> ''),
    -- Both are null if the server needs no password.
    password_ciphertext       bytea,
    key_id                    text,
    tls_mode                  text        NOT NULL CHECK (tls_mode IN ('disable', 'require', 'verify-ca', 'verify-full')),
    -- Empty means the authorities that the operating system trusts.
    ca_certificate            text        NOT NULL DEFAULT '',
    max_connections           integer     NOT NULL CHECK (max_connections BETWEEN 1 AND 100),
    statement_timeout_seconds integer     NOT NULL CHECK (statement_timeout_seconds BETWEEN 1 AND 86400),
    row_limit                 integer     NOT NULL CHECK (row_limit BETWEEN 1 AND 500000),
    byte_limit_megabytes      integer     NOT NULL CHECK (byte_limit_megabytes BETWEEN 1 AND 1000),
    time_zone                 text        NOT NULL CHECK (time_zone <> ''),
    default_access            text        NOT NULL CHECK (default_access IN ('none', 'view', 'explore', 'sql')),
    expose_user_identity      boolean     NOT NULL,
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    CHECK ((password_ciphertext IS NULL) = (key_id IS NULL)),
    CHECK (ca_certificate = '' OR tls_mode IN ('verify-ca', 'verify-full'))
);

CREATE TABLE plotgres.connection_grants (
    connection_id uuid NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    access        text NOT NULL CHECK (access IN ('none', 'view', 'explore', 'sql')),
    PRIMARY KEY (connection_id, user_id)
);

CREATE INDEX connection_grants_user_id_idx ON plotgres.connection_grants (user_id);
