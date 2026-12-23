-- The SQL editor suggests values of columns that have only a few. An administrator can turn that off
-- for a connection. The values that the schema fixes, such as those of an enum, are suggested anyway.
ALTER TABLE plotgres.connections ADD COLUMN forbid_value_suggestions boolean NOT NULL DEFAULT false;
