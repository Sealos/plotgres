-- What people get because they are in a group at a sign-in provider. The name of a group is
-- text of the provider, and is compared exactly as it is.
CREATE TABLE plotgres.group_mappings (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- The identifier in the settings, such as oidc.
    provider              text        NOT NULL CHECK (provider ~ '^[a-z]+$'),
    group_name            text        COLLATE "C" NOT NULL CHECK (char_length(group_name) BETWEEN 1 AND 500),
    -- Null if the group decides only about connections.
    role                  text        CHECK (role IN ('administrator', 'editor', 'viewer')),
    -- Whether an environment variable decides the role. Then it cannot be changed in Plotgres.
    role_from_environment boolean     NOT NULL DEFAULT false,
    created_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, group_name),
    CHECK (role IS NOT NULL OR NOT role_from_environment)
);

-- There is no level "none": a group gives access and never takes it.
CREATE TABLE plotgres.group_mapping_access (
    mapping_id    uuid NOT NULL REFERENCES plotgres.group_mappings ON DELETE CASCADE,
    connection_id uuid NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    access        text NOT NULL CHECK (access IN ('view', 'explore', 'sql')),
    PRIMARY KEY (mapping_id, connection_id)
);
CREATE INDEX group_mapping_access_connection_id_idx ON plotgres.group_mapping_access (connection_id);

-- Which mapped groups a person was in at their last sign-in with this identity. Their other
-- groups are not stored. It ends with the identity and with the mapping.
CREATE TABLE plotgres.identity_groups (
    identity_id uuid NOT NULL REFERENCES plotgres.user_identities ON DELETE CASCADE,
    mapping_id  uuid NOT NULL REFERENCES plotgres.group_mappings ON DELETE CASCADE,
    PRIMARY KEY (identity_id, mapping_id)
);
CREATE INDEX identity_groups_mapping_id_idx ON plotgres.identity_groups (mapping_id);

-- Groups that gave a role and ended without the provider saying that the person left them: they
-- disconnected it, or did not sign in there in time. A lower role from there goes on, until the
-- same identity is confirmed again or an administrator chooses a role. The identity can be gone.
CREATE TABLE plotgres.role_holds (
    user_id    uuid NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    issuer     text NOT NULL CHECK (char_length(issuer) BETWEEN 1 AND 1000),
    subject    text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 255),
    mapping_id uuid NOT NULL REFERENCES plotgres.group_mappings ON DELETE CASCADE,
    PRIMARY KEY (user_id, mapping_id, issuer, subject)
);
CREATE INDEX role_holds_mapping_id_idx ON plotgres.role_holds (mapping_id);

ALTER TABLE plotgres.user_identities
    -- When the provider last said in which groups the person is, and how many it named.
    ADD COLUMN groups_read_at timestamptz,
    ADD COLUMN group_count    integer CHECK (group_count >= 0),
    -- Why the groups could not be read at the last sign-in, or null.
    ADD COLUMN groups_problem text    CHECK (groups_problem ~ '^[a-z]+(_[a-z]+)*$'),
    -- Whether what the groups gave ended by a sign-in with a password, and the person did not sign in
    -- with this identity again.
    ADD COLUMN groups_ended_by_password boolean NOT NULL DEFAULT false;

ALTER TABLE plotgres.users
    -- The role that an administrator gave, while users.role is another one's decision: that of a
    -- group, or see role_held. Null if users.role is the one that was given.
    ADD COLUMN role_by_hand  text CHECK (role_by_hand IN ('administrator', 'editor', 'viewer')),
    -- Set if no group decides the role any more, and it stays all the same: last_administrator, or
    -- the provider of the one in role_holds that counts.
    ADD COLUMN role_held     text CHECK (role_held ~ '^[a-z]+(_[a-z]+)*$'),
    -- Set for someone who has an account only because of a group: active, or ended when they are
    -- in none any more. An administrator never decided about them.
    ADD COLUMN group_account text CHECK (group_account IN ('active', 'ended')),
    -- Whether they had something from groups after their last sign-in. That was then through a provider, also if
    -- an administrator removed the groups since. The tokens of these people pause.
    ADD COLUMN signed_in_with_groups boolean NOT NULL DEFAULT false,
    ADD CHECK (role_held IS NULL OR role_by_hand IS NOT NULL);

-- How long access from groups lasts without a new sign-in. Null is as long as any session.
ALTER TABLE plotgres.instance_settings ADD COLUMN group_session_hours integer CHECK (group_session_hours BETWEEN 1 AND 720);
