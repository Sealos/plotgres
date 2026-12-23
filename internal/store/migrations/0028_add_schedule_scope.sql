-- What a token with this scope makes goes on after the token: schedules of questions, and alerts for its person.
ALTER TABLE plotgres.api_token_scopes
    DROP CONSTRAINT api_token_scopes_scope_check,
    ADD CONSTRAINT api_token_scopes_scope_check CHECK (scope IN ('library:read', 'library:write', 'schema:read', 'sql:run', 'schedule:write'));
