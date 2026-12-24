-- The certificate with which Plotgres proves to a database who it is, and its encrypted key.
ALTER TABLE plotgres.connections
    ADD COLUMN client_certificate    text NOT NULL DEFAULT '',
    ADD COLUMN client_key_ciphertext bytea,
    ADD COLUMN client_key_key_id     text,
    ADD CHECK ((client_certificate = '') = (client_key_ciphertext IS NULL)),
    ADD CHECK ((client_key_ciphertext IS NULL) = (client_key_key_id IS NULL)),
    ADD CHECK (client_certificate = '' OR tls_mode <> 'disable');
