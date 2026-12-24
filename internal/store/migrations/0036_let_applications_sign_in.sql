-- Applications connect to the MCP server by sending people here to sign in. These are the hosts whose
-- applications may. Without any, nobody can. The environment of the server can decide them instead.
CREATE TABLE plotgres.application_hosts (
    host     text    PRIMARY KEY CHECK (host ~ '^[a-z0-9.-]+(:[0-9]{1,5})?$' AND char_length(host) <= 260),
    position integer NOT NULL CHECK (position > 0)
);

-- What somebody allowed an application is an access token of theirs. Its secrets change all the time, so
-- they are in the table below, and the host of the application is here in the place of a hash.
ALTER TABLE plotgres.api_tokens
    ALTER COLUMN token_hash DROP NOT NULL,
    ADD COLUMN application_host text,
    ADD CONSTRAINT api_tokens_application_check
        CHECK ((token_hash IS NULL) = (application_host IS NOT NULL) AND (application_host IS NULL OR user_id IS NOT NULL));

CREATE TABLE plotgres.api_token_applications (
    token_id          uuid        PRIMARY KEY REFERENCES plotgres.api_tokens ON DELETE CASCADE,
    client_id         text        NOT NULL,
    -- The code with which the application fetches the first tokens, once. Until then, nobody sees the row.
    code_hash         bytea       NOT NULL UNIQUE CHECK (octet_length(code_hash) = 32),
    code_expires_at   timestamptz NOT NULL,
    code_used_at      timestamptz,
    -- What the application has to know and to repeat with the code.
    code_challenge    text        NOT NULL,
    redirect_uri      text        NOT NULL,
    access_hash       bytea       UNIQUE CHECK (octet_length(access_hash) = 32),
    access_expires_at timestamptz,
    -- The part of a refresh token that stays, the one that works now, and the one before it.
    family_hash       bytea       UNIQUE CHECK (octet_length(family_hash) = 32),
    refresh_hash      bytea       CHECK (octet_length(refresh_hash) = 32),
    previous_hash     bytea       CHECK (octet_length(previous_hash) = 32),
    refreshed_at      timestamptz,
    CHECK (num_nulls(code_used_at, access_hash, access_expires_at, family_hash, refresh_hash, refreshed_at) IN (0, 6))
);

-- Those that were never fetched, to delete them.
CREATE INDEX api_token_applications_waiting_idx ON plotgres.api_token_applications (code_expires_at) WHERE code_used_at IS NULL;
