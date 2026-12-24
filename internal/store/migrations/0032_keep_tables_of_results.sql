-- The tables that a stored result has rows of. The database can change after that, for example a view in it, and a public
-- link still shows what was stored. So these are looked for when the query runs.
CREATE TABLE plotgres.question_result_tables (
    result_id   uuid NOT NULL REFERENCES plotgres.question_results ON DELETE CASCADE,
    -- In the database that was asked. It finds the table after somebody renamed it, and the names find it after
    -- somebody made it again.
    relation_id oid  NOT NULL,
    -- A name has 63 bytes at most in the encoding of its own database, and can have more in ours.
    schema_name text NOT NULL CHECK (char_length(schema_name) <= 63),
    table_name  text NOT NULL CHECK (char_length(table_name) <= 63),
    PRIMARY KEY (result_id, relation_id)
);

-- Why these can be too few, or empty if they are all. Null for a result that a version before this one stored.
ALTER TABLE plotgres.question_results ADD COLUMN tables_doubt text;
