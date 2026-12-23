-- Groups of people that administrators make in Plotgres. Those of sign-in providers are in
-- group_mappings, because there the provider says who is in them.
CREATE TABLE plotgres.people_groups (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text        NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX people_groups_name_key ON plotgres.people_groups (lower(name));

CREATE TABLE plotgres.people_group_members (
    group_id uuid NOT NULL REFERENCES plotgres.people_groups ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX people_group_members_user_id_idx ON plotgres.people_group_members (user_id);

-- There is no level "none": a group gives access and never takes it.
CREATE TABLE plotgres.people_group_access (
    group_id      uuid NOT NULL REFERENCES plotgres.people_groups ON DELETE CASCADE,
    connection_id uuid NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    access        text NOT NULL CHECK (access IN ('view', 'explore', 'sql')),
    PRIMARY KEY (group_id, connection_id)
);
CREATE INDEX people_group_access_connection_id_idx ON plotgres.people_group_access (connection_id);
