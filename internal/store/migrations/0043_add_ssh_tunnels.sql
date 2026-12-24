-- The SSH server through which a database is reached. An empty host means directly.
ALTER TABLE plotgres.connections
    ADD COLUMN ssh_host           text    NOT NULL DEFAULT '' CHECK (char_length(ssh_host) <= 253),
    ADD COLUMN ssh_port           integer NOT NULL DEFAULT 22 CHECK (ssh_port BETWEEN 1 AND 65535),
    ADD COLUMN ssh_username       text    NOT NULL DEFAULT '',
    -- The public key of the server, which nothing but this may answer with.
    ADD COLUMN ssh_host_key       text    NOT NULL DEFAULT '',
    ADD COLUMN ssh_key_ciphertext bytea,
    ADD COLUMN ssh_key_key_id     text,
    ADD CHECK ((ssh_host = '') = (ssh_username = '') AND (ssh_host = '') = (ssh_host_key = '') AND (ssh_host = '') = (ssh_key_ciphertext IS NULL)),
    ADD CHECK ((ssh_key_ciphertext IS NULL) = (ssh_key_key_id IS NULL));
