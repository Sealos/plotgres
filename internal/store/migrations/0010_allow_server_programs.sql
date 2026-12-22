-- Whether the role may run programs or write files on the database server. Connections
-- that exist keep working, so it is on for all of them: which roles can do that is known
-- only to their servers. The default for new ones is for instances of the version before,
-- which can still create connections during an update and do not know the column.
ALTER TABLE plotgres.connections ADD COLUMN allow_server_programs boolean NOT NULL DEFAULT true;
ALTER TABLE plotgres.connections ALTER COLUMN allow_server_programs SET DEFAULT false;
