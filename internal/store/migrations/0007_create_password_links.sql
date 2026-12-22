-- Null until the user chooses a password with a link. Nobody can sign in without one.
ALTER TABLE plotgres.users ALTER COLUMN password_hash DROP NOT NULL;
ALTER TABLE plotgres.users ADD COLUMN last_sign_in_at timestamptz;
-- Sessions that ended are gone, so for some people nothing is known.
UPDATE plotgres.users u
SET last_sign_in_at = (SELECT max(s.created_at) FROM plotgres.sessions s WHERE s.user_id = u.id);

-- The primary key makes a new link replace the previous one.
CREATE TABLE plotgres.password_links (
    user_id    uuid        PRIMARY KEY REFERENCES plotgres.users ON DELETE CASCADE,
    token_hash bytea       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    expires_at timestamptz NOT NULL
);
