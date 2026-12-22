-- Creating the schema needs CREATE on the database even when it already exists,
-- so an administrator can create it beforehand for a role without that privilege.
DO $$
BEGIN
    IF to_regnamespace('plotgres') IS NULL THEN
        CREATE SCHEMA plotgres;
    END IF;
END
$$;

CREATE TABLE plotgres.schema_migrations (
    version    integer     PRIMARY KEY,
    name       text        NOT NULL,
    checksum   bytea       NOT NULL,
    applied_at timestamptz NOT NULL DEFAULT now()
);
