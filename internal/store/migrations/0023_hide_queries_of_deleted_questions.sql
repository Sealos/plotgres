-- A question that was private when it was deleted for good leaves its queries behind, in the histories
-- of people who ran it while it was shared. Then this has its owner, and only they and administrators
-- see the SQL. It is null for everything else. Not a foreign key: it is only compared.
ALTER TABLE plotgres.executions ADD COLUMN private_to uuid;
