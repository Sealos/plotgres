-- Two more channels: Microsoft Teams, and webhooks that any program can receive.
ALTER TABLE plotgres.deliveries
    DROP CONSTRAINT deliveries_channel_check,
    ADD CONSTRAINT deliveries_channel_check CHECK (channel IN ('email', 'slack', 'teams', 'webhook'));

-- The addresses that an administrator entered in the app. Those of the server win over them.
-- Messages name them by their name, because the address is a secret: whoever knows it can send.
CREATE TABLE plotgres.webhooks (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    channel            text        NOT NULL CHECK (channel IN ('teams', 'webhook')),
    name               text        NOT NULL CHECK (name <> ''),
    -- The address, encrypted like the password of a connection.
    address_ciphertext bytea       NOT NULL,
    address_key_id     text        NOT NULL,
    -- What signs the messages, encrypted too. Teams checks no signature.
    secret_ciphertext  bytea,
    secret_key_id      text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CHECK ((channel = 'webhook') = (secret_ciphertext IS NOT NULL)),
    CHECK (num_nulls(secret_ciphertext, secret_key_id) IN (0, 2))
);

CREATE UNIQUE INDEX webhooks_name_idx ON plotgres.webhooks (channel, lower(name));
