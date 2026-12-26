-- When somebody else than its owner first saw a result on a dashboard of the team, for the first steps of a new
-- installation. It is set once. Who it was, and on which dashboard, is not stored.
ALTER TABLE plotgres.instance_settings ADD COLUMN dashboard_seen_at timestamptz;
