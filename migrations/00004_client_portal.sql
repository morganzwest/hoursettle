-- +goose Up

-- Shown on invoices and in the client portal. Kept apart from settings, so
-- that reading those does not load the picture as well.
CREATE TABLE logo (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    type     text NOT NULL CHECK (type IN ('image/png', 'image/jpeg', 'image/webp')),
    image    bytea NOT NULL,
    version  text NOT NULL -- changes with the picture, so browsers can keep it
);

-- The client portal, where people at a client see their own work. It is off
-- until an admin turns it on, and then only for the clients chosen.
CREATE TABLE portal_settings (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    enabled  boolean NOT NULL DEFAULT false,
    colour   text NOT NULL DEFAULT '' CHECK (colour ~ '^(#[0-9a-f]{6})?$'),
    welcome  text NOT NULL DEFAULT '',
    -- What clients can see. app.PortalView gives the meaning of each key.
    view     jsonb NOT NULL
);
INSERT INTO portal_settings (view) VALUES
    ('{"time": "entries", "descriptions": true, "hoursLeft": true, "invoices": true, "downloads": true}');

CREATE TABLE client_portals (
    client_id bigint PRIMARY KEY REFERENCES clients ON DELETE CASCADE,
    enabled   boolean NOT NULL,
    view      jsonb -- null uses portal_settings
);

-- People at a client. They are not users: they have a sign-in of their own,
-- which reaches nothing but the portal.
CREATE TABLE contacts (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    client_id       bigint NOT NULL REFERENCES clients ON DELETE CASCADE,
    name            text NOT NULL,
    email           text NOT NULL,
    password_hash   text, -- null until they accept their invite
    session_version integer NOT NULL DEFAULT 1,
    -- A one-time link to choose a password.
    link_hash       bytea UNIQUE,
    link_expires_at timestamptz,
    last_sign_in_at timestamptz,
    CHECK ((link_hash IS NULL) = (link_expires_at IS NULL))
);
CREATE UNIQUE INDEX contacts_email_idx ON contacts (lower(email));
CREATE INDEX contacts_client_idx ON contacts (client_id);

-- +goose Down
DROP TABLE contacts, client_portals, portal_settings, logo;
