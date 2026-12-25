-- All names that lists of the team have or had, and not only those of deleted ones. So a backup without the lists still says which
-- names questions of the team can have. A question of the team never has another one, see internal/library/readers.go.
ALTER TABLE plotgres.former_lists RENAME TO team_list_names;
ALTER TABLE plotgres.team_list_names RENAME CONSTRAINT former_lists_pkey TO team_list_names_pkey;
ALTER TABLE plotgres.team_list_names RENAME CONSTRAINT former_lists_name_check TO team_list_names_name_check;
ALTER TABLE plotgres.team_list_names RENAME CONSTRAINT former_lists_connection_id_fkey TO team_list_names_connection_id_fkey;
INSERT INTO plotgres.team_list_names (connection_id, name)
SELECT connection_id, name FROM plotgres.lists WHERE NOT is_private
ON CONFLICT DO NOTHING;
