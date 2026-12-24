-- The authenticator app of a person. A row is there only once a code proved that the app works.
CREATE TABLE plotgres.second_factors (
    user_id       uuid        PRIMARY KEY REFERENCES plotgres.users ON DELETE CASCADE,
    -- Another one for each setup, so that what was begun before cannot replace it.
    id            uuid        NOT NULL DEFAULT gen_random_uuid(),
    -- Encrypted, together with the name of the key.
    secret        bytea       NOT NULL,
    -- The period of the last code that was used. Only later ones count.
    last_period   bigint      NOT NULL,
    -- Wrong codes in a row, and until when they stop all others.
    failures      integer     NOT NULL DEFAULT 0 CHECK (failures >= 0),
    stopped_until timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Each works once, and is deleted then. They are long random values, so a plain hash is enough.
CREATE TABLE plotgres.recovery_codes (
    user_id   uuid  NOT NULL REFERENCES plotgres.second_factors ON DELETE CASCADE,
    code_hash bytea NOT NULL CHECK (octet_length(code_hash) = 32),
    PRIMARY KEY (user_id, code_hash)
);

-- Whether a session was started with a password and nothing else. Of those that exist nobody knows.
ALTER TABLE plotgres.sessions ADD COLUMN password_only boolean NOT NULL DEFAULT true;

ALTER TABLE plotgres.instance_settings ADD COLUMN second_factor_required boolean NOT NULL DEFAULT false;
