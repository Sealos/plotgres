-- With whom a person signs in at an identity provider. Not an email address, which can
-- change and can belong to someone else later.
CREATE TABLE plotgres.user_identities (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    issuer       text        NOT NULL CHECK (char_length(issuer) BETWEEN 1 AND 1000),
    subject      text        NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 255),
    created_at   timestamptz NOT NULL DEFAULT now(),
    -- The domain that the provider confirmed at the last sign-in. It tells who is still let
    -- in after the list of domains changed.
    domain       text        CHECK (char_length(domain) BETWEEN 1 AND 254),
    last_used_at timestamptz,
    UNIQUE (issuer, subject),
    -- One for each issuer. Otherwise whoever gets the address of someone who left could be
    -- connected to the account of that person too. It is also the index for user_id.
    UNIQUE (user_id, issuer)
);

-- Whether a sign-in through a provider may connect itself to the user by the email alone.
-- It ends with the first connection, because the address can belong to someone else later.
ALTER TABLE plotgres.users ADD COLUMN connect_by_email boolean NOT NULL DEFAULT true;
