-- Tokens with which programs use the API. There are none until an administrator allows them, and the
-- MCP server has a switch of its own. The tokens of somebody without a password pause that many days after
-- their last sign-in, or never if it is 0. The environment of the server can decide all four instead.
ALTER TABLE plotgres.instance_settings
    ADD COLUMN api_tokens_enabled boolean NOT NULL DEFAULT false,
    ADD COLUMN api_token_max_days integer NOT NULL DEFAULT 90 CHECK (api_token_max_days BETWEEN 1 AND 3650),
    ADD COLUMN api_token_sign_in_days integer NOT NULL DEFAULT 30 CHECK (api_token_sign_in_days BETWEEN 0 AND 3650),
    ADD COLUMN mcp_enabled        boolean NOT NULL DEFAULT false;

-- A token that is revoked is deleted.
CREATE TABLE plotgres.api_tokens (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash   bytea       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    -- The person whose access it has. Null for a service token, which is nobody: it cannot sign in,
    -- and has the role and the access of this table and the one below.
    user_id      uuid        REFERENCES plotgres.users ON DELETE CASCADE,
    role         text        CHECK (role IN ('editor', 'viewer')),
    name         text        NOT NULL CHECK (name ~ '\S'),
    -- Who made it. A service token stays when that person is gone.
    created_by   uuid        REFERENCES plotgres.users ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL CHECK (expires_at > created_at),
    last_used_at timestamptz,
    CHECK ((user_id IS NULL) = (role IS NOT NULL))
);

CREATE INDEX api_tokens_user_id_idx ON plotgres.api_tokens (user_id);
CREATE INDEX api_tokens_created_by_idx ON plotgres.api_tokens (created_by);
CREATE INDEX api_tokens_expires_at_idx ON plotgres.api_tokens (expires_at);

CREATE TABLE plotgres.api_token_scopes (
    token_id uuid NOT NULL REFERENCES plotgres.api_tokens ON DELETE CASCADE,
    scope    text NOT NULL CHECK (scope IN ('library:read', 'library:write', 'schema:read', 'sql:run')),
    PRIMARY KEY (token_id, scope)
);

-- The access levels of service tokens. Where there is none, the token has no access: the default of a
-- connection is for people.
CREATE TABLE plotgres.api_token_grants (
    token_id      uuid NOT NULL REFERENCES plotgres.api_tokens ON DELETE CASCADE,
    connection_id uuid NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    access        text NOT NULL CHECK (access IN ('view', 'explore', 'sql')),
    PRIMARY KEY (token_id, connection_id)
);

CREATE INDEX api_token_grants_connection_id_idx ON plotgres.api_token_grants (connection_id);

-- The token that ran a query. The name is as it was then, and the token can be gone since. A query
-- of a service token has no person.
ALTER TABLE plotgres.executions
    ADD COLUMN token_id   uuid,
    ADD COLUMN token_name text,
    ALTER COLUMN user_id DROP NOT NULL,
    ADD CONSTRAINT executions_user_check CHECK (user_id IS NOT NULL OR token_id IS NOT NULL),
    ADD CONSTRAINT executions_token_check CHECK ((token_id IS NULL) = (token_name IS NULL));

-- What a token runs now, to list and to cancel it.
CREATE INDEX executions_token_id_idx ON plotgres.executions (token_id, started_at) WHERE token_id IS NOT NULL AND status = 'running';

-- The same for what somebody did with a token.
ALTER TABLE plotgres.audit_events
    ADD COLUMN token_id   uuid,
    ADD COLUMN token_name text,
    ADD CHECK ((token_id IS NULL) = (token_name IS NULL));
