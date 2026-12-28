-- +goose Up

-- Roles. Admins manage people, sign-in and settings, and do everything a
-- manager does. Everyone who was a manager could do that, so they keep it.
ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE links DROP CONSTRAINT links_role_check;
UPDATE users SET role = 'admin' WHERE role = 'manager';
UPDATE links SET role = 'admin' WHERE role = 'manager';
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('member', 'manager', 'admin'));
ALTER TABLE links ADD CONSTRAINT links_role_check CHECK (role IN ('member', 'manager', 'admin'));

-- Sales and customer success teams. Being on one shows a member the clients
-- it looks after, and what they are charged if sees_money is set.
CREATE TABLE teams (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('sales', 'success')),
    sees_money boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX teams_name_idx ON teams (lower(name));

CREATE TABLE team_members (
    team_id bigint NOT NULL REFERENCES teams ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    lead    boolean NOT NULL DEFAULT false, -- can choose who looks after each client
    PRIMARY KEY (team_id, user_id)
);
CREATE INDEX team_members_user_idx ON team_members (user_id);

CREATE TABLE client_teams (
    client_id bigint NOT NULL REFERENCES clients ON DELETE CASCADE,
    team_id   bigint NOT NULL REFERENCES teams ON DELETE CASCADE,
    owner_id  bigint, -- always on the team, and cleared when they leave it
    PRIMARY KEY (client_id, team_id),
    FOREIGN KEY (team_id, owner_id) REFERENCES team_members (team_id, user_id) ON DELETE SET NULL (owner_id)
);
CREATE INDEX client_teams_team_idx ON client_teams (team_id, owner_id);

ALTER TABLE links ADD COLUMN team_id bigint REFERENCES teams ON DELETE SET NULL;

-- Sign-in. Secrets are encrypted with HOURSETTLE_SECRET_KEY, never stored as
-- they are.
CREATE TABLE auth_settings (
    only_row       boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    password_on    boolean NOT NULL DEFAULT true,
    passkeys_on    boolean NOT NULL DEFAULT true,
    codes          text NOT NULL DEFAULT 'optional' CHECK (codes IN ('off', 'optional', 'required')),
    sso_domains    text[] NOT NULL DEFAULT '{}',
    sso_create     boolean NOT NULL DEFAULT false,
    oidc_on        boolean NOT NULL DEFAULT false,
    oidc_name      text NOT NULL DEFAULT '',
    oidc_issuer    text NOT NULL DEFAULT '',
    oidc_client_id text NOT NULL DEFAULT '',
    oidc_secret    bytea,
    saml_on        boolean NOT NULL DEFAULT false,
    saml_name      text NOT NULL DEFAULT '',
    saml_metadata  text NOT NULL DEFAULT '',
    scim_on        boolean NOT NULL DEFAULT false,
    scim_token     bytea, -- a hash
    scim_token_at  timestamptz,
    CHECK (password_on OR oidc_on OR saml_on)
);
INSERT INTO auth_settings DEFAULT VALUES;

-- Someone who only ever uses SSO has no password.
ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;
-- Identifies the user to passkeys, without revealing anything about them.
ALTER TABLE users ADD COLUMN handle uuid NOT NULL DEFAULT gen_random_uuid();
CREATE UNIQUE INDEX users_handle_idx ON users (handle);
ALTER TABLE users ADD COLUMN scim_id text;
ALTER TABLE users ADD COLUMN scim_deleted boolean NOT NULL DEFAULT false;

CREATE TABLE passkeys (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id       bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    name          text NOT NULL,
    credential_id bytea NOT NULL UNIQUE,
    credential    jsonb NOT NULL,
    created_at    timestamptz NOT NULL,
    last_used_at  timestamptz
);
CREATE INDEX passkeys_user_idx ON passkeys (user_id);

CREATE TABLE authenticators (
    user_id      bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    secret       bytea NOT NULL,
    confirmed    boolean NOT NULL DEFAULT false, -- the first code has been entered
    last_step    bigint NOT NULL DEFAULT 0,      -- so no code works twice
    failures     integer NOT NULL DEFAULT 0,
    locked_until timestamptz
);

CREATE TABLE recovery_codes (
    user_id   bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    code_hash bytea NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);

-- Who a user is at an identity provider.
CREATE TABLE identities (
    provider text NOT NULL CHECK (provider IN ('oidc', 'saml')),
    issuer   text NOT NULL,
    subject  text NOT NULL,
    user_id  bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    PRIMARY KEY (provider, issuer, subject)
);
CREATE INDEX identities_user_idx ON identities (user_id);

-- SAML answers arrive without the browser's cookie, so the request waits here
-- until the browser that started it comes back to collect the result.
CREATE TABLE saml_requests (
    relay_hash bytea PRIMARY KEY,
    request_id text NOT NULL,
    answer     jsonb,
    expires_at timestamptz NOT NULL
);

-- Groups sent by the identity provider. Linking one to a team hands that
-- team's membership to the group.
CREATE TABLE scim_groups (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name        text NOT NULL,
    external_id text,
    team_id     bigint REFERENCES teams ON DELETE SET NULL
);
CREATE UNIQUE INDEX scim_groups_name_idx ON scim_groups (lower(name));

CREATE TABLE scim_group_members (
    group_id bigint NOT NULL REFERENCES scim_groups ON DELETE CASCADE,
    user_id  bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    PRIMARY KEY (group_id, user_id)
);

-- +goose Down
DROP TABLE scim_group_members, scim_groups, saml_requests, identities, recovery_codes, authenticators, passkeys, auth_settings;
ALTER TABLE users DROP COLUMN handle, DROP COLUMN scim_id, DROP COLUMN scim_deleted;
UPDATE users SET password_hash = '' WHERE password_hash IS NULL;
ALTER TABLE users ALTER COLUMN password_hash SET NOT NULL;
ALTER TABLE links DROP COLUMN team_id;
DROP TABLE client_teams, team_members, teams;
ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE links DROP CONSTRAINT links_role_check;
UPDATE users SET role = 'manager' WHERE role = 'admin';
UPDATE links SET role = 'manager' WHERE role = 'admin';
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('member', 'manager'));
ALTER TABLE links ADD CONSTRAINT links_role_check CHECK (role IN ('member', 'manager'));
