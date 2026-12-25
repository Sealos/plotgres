-- Addresses to which programs send events. Each one is for a single folder of the team.
CREATE TABLE plotgres.event_addresses (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text        NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 100),
    -- Null once the folder was deleted. The address then takes nothing any more.
    folder_id    uuid        REFERENCES plotgres.folders ON DELETE SET NULL,
    -- Who made it. It works only as long as they may write events.
    owner_id     uuid        NOT NULL REFERENCES plotgres.users,
    -- Null once it was withdrawn. The row stays for the name beside its events.
    secret_hash  bytea       UNIQUE CHECK (octet_length(secret_hash) = 32),
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE INDEX event_addresses_folder_id_idx ON plotgres.event_addresses (folder_id);
CREATE INDEX event_addresses_owner_id_idx ON plotgres.event_addresses (owner_id);

ALTER TABLE plotgres.chart_events
    -- The address that sent it, or null if a person wrote it.
    ADD COLUMN address_id  uuid REFERENCES plotgres.event_addresses,
    -- What the program calls it, so that sending it again changes it. Null if it has no such name, or if somebody moved it to
    -- another folder: it is not one of the address any more then.
    ADD COLUMN address_key text CHECK (char_length(address_key) BETWEEN 1 AND 200),
    ADD CONSTRAINT chart_events_address_check CHECK (address_id IS NOT NULL OR address_key IS NULL);

CREATE UNIQUE INDEX chart_events_address_key_idx ON plotgres.chart_events (address_id, address_key) WHERE address_key IS NOT NULL;
CREATE INDEX chart_events_address_id_idx ON plotgres.chart_events (address_id, created_at) WHERE address_id IS NOT NULL;
