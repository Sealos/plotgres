-- Whether the last change came from a program with an access token, so that people see it beside the name.
ALTER TABLE plotgres.questions ADD COLUMN updated_with_token boolean NOT NULL DEFAULT false;
ALTER TABLE plotgres.dashboards ADD COLUMN updated_with_token boolean NOT NULL DEFAULT false;
