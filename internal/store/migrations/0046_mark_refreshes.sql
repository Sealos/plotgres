-- The queries of dashboards that refresh by themselves. They must not push those that people ran out of the history.
-- As for visitors, the question has their SQL.
ALTER TABLE plotgres.executions
    ADD COLUMN refreshed boolean NOT NULL DEFAULT false,
    DROP CONSTRAINT executions_sql_check,
    ADD CONSTRAINT executions_sql_check CHECK (sql IS NOT NULL OR share_link_id IS NOT NULL OR refreshed);
CREATE INDEX executions_refreshed_idx ON plotgres.executions (started_at) WHERE refreshed;
