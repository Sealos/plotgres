-- The key with which a connection proves to its database who runs a query. It is encrypted like
-- the password of the connection. Without a row, the database has to believe the name.
CREATE TABLE plotgres.connection_identity_keys (
    connection_id uuid  PRIMARY KEY REFERENCES plotgres.connections ON DELETE CASCADE,
    -- How the database of the connection calls it. It says nothing about the key.
    name          text  NOT NULL,
    ciphertext    bytea NOT NULL,
    key_id        text  NOT NULL
);
