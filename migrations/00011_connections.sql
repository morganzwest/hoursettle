-- +goose Up

-- Files of time that were imported, so that one can be undone.
CREATE TABLE imports (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind       text NOT NULL CHECK (kind IN ('clients', 'projects', 'time')),
    file       text NOT NULL,
    added      integer NOT NULL,
    by_name    text NOT NULL,
    created_at timestamptz NOT NULL,
    undone_at  timestamptz
);
ALTER TABLE time_entries
    ADD COLUMN import_id bigint REFERENCES imports,
    -- What the line said when it was imported, hashed. It stays the same if the
    -- entry is changed, so that importing the file again does not add it again.
    ADD COLUMN import_key bytea UNIQUE;
CREATE INDEX time_entries_import_idx ON time_entries (import_id) WHERE import_id IS NOT NULL;

-- Keys for other programs. Only a hash is kept.
CREATE TABLE api_keys (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name         text NOT NULL,
    hash         bytea NOT NULL UNIQUE,
    ending       text NOT NULL, -- its last characters, to recognise it by
    permissions  text[] NOT NULL,
    last_day     date,
    created_by   bigint REFERENCES users,
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz
);
CREATE UNIQUE INDEX api_keys_name_idx ON api_keys (lower(name));

-- Addresses to tell when something happens.
CREATE TABLE webhooks (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    url        text NOT NULL,
    events     text[] NOT NULL,
    enabled    boolean NOT NULL DEFAULT true,
    secret     bytea NOT NULL, -- encrypted
    created_at timestamptz NOT NULL
);

-- Messages to those addresses, and what became of them.
CREATE TABLE webhook_messages (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    webhook_id bigint NOT NULL REFERENCES webhooks ON DELETE CASCADE,
    message_id text NOT NULL, -- the same each time it is sent
    event      text NOT NULL,
    body       text NOT NULL,
    status     text NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'accepted', 'failed', 'cancelled')),
    attempts   integer NOT NULL DEFAULT 0,
    next_at    timestamptz NOT NULL,
    answer     integer, -- the HTTP status
    problem    text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    tried_at   timestamptz
);
CREATE INDEX webhook_messages_waiting_idx ON webhook_messages (next_at) WHERE status = 'waiting';
CREATE INDEX webhook_messages_webhook_idx ON webhook_messages (webhook_id, id);

-- Sets of accounts there have been a connection to. What was sent to one stays
-- with it, whatever is connected later.
CREATE TABLE books (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider text NOT NULL CHECK (provider IN ('xero', 'quickbooks')),
    org_id   text NOT NULL,
    name     text NOT NULL,
    -- Where sales go there, and the tax rate there for each of ours, by basis
    -- points. Empty until an admin chooses.
    account      text NOT NULL DEFAULT '',
    account_name text NOT NULL DEFAULT '',
    taxes        jsonb NOT NULL DEFAULT '{}',
    send         boolean NOT NULL DEFAULT false, -- invoices when they are issued
    UNIQUE (provider, org_id)
);

-- The company's app at Xero or QuickBooks, and the connection made with it.
CREATE TABLE accounting (
    only_row       boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    provider       text NOT NULL DEFAULT '' CHECK (provider IN ('', 'xero', 'quickbooks')),
    client_id      text NOT NULL DEFAULT '',
    client_secret  bytea, -- encrypted, for the app above only
    sandbox        boolean NOT NULL DEFAULT false, -- QuickBooks development keys
    -- Raised by each new connection, so that work begun under an old one
    -- cannot write to it.
    connection     bigint NOT NULL DEFAULT 0,
    book_id        bigint REFERENCES books, -- null if not connected
    remote_id      text NOT NULL DEFAULT '', -- Xero's name for the connection
    access_token   bytea, -- encrypted
    access_until   timestamptz,
    refresh_token  bytea, -- encrypted
    signed_out     boolean NOT NULL DEFAULT false,
    checked_at     timestamptz, -- when payments were last read
    next_check_at  timestamptz,
    -- While the service cannot be used, everything waits until retry_at.
    problem        text NOT NULL DEFAULT '',
    retry_at       timestamptz
);
INSERT INTO accounting DEFAULT VALUES;

-- Which contact there stands for a client.
CREATE TABLE book_contacts (
    book_id   bigint NOT NULL REFERENCES books,
    client_id bigint NOT NULL REFERENCES clients ON DELETE CASCADE,
    remote_id text NOT NULL,
    name      text NOT NULL,
    PRIMARY KEY (book_id, client_id)
);

-- An invoice in a set of accounts.
CREATE TABLE book_invoices (
    book_id    bigint NOT NULL REFERENCES books,
    invoice_id bigint NOT NULL REFERENCES invoices ON DELETE CASCADE,
    -- waiting: to be sent. sending: asked for, and not known to have worked.
    -- stopped: needs a person. sent: it is there.
    state      text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'sending', 'stopped', 'sent')),
    problem    text NOT NULL DEFAULT '',
    -- What a person can do about the problem.
    remedy     text NOT NULL DEFAULT '' CHECK (remedy IN ('', 'contact')),
    add_client boolean NOT NULL DEFAULT false, -- a manager said to
    attempts   integer NOT NULL DEFAULT 0,
    next_at    timestamptz NOT NULL,
    asked_at   timestamptz, -- when it was last asked for, unless that was refused
    asked_contact text NOT NULL DEFAULT '', -- and for whom there
    remote_id  text,
    -- How it was there when last read.
    seen       text NOT NULL DEFAULT '' CHECK (seen IN ('', 'unpaid', 'paid', 'void')),
    total_pence bigint,
    our_pence  bigint, -- its total here
    paid_pence bigint NOT NULL DEFAULT 0,
    seen_at    timestamptz,
    PRIMARY KEY (book_id, invoice_id),
    UNIQUE (book_id, remote_id),
    CHECK ((state = 'sent') = (remote_id IS NOT NULL))
);
CREATE INDEX book_invoices_invoice_idx ON book_invoices (invoice_id);

-- +goose Down
DROP TABLE book_invoices, book_contacts, accounting, books, webhook_messages, webhooks, api_keys;
ALTER TABLE time_entries DROP COLUMN import_id, DROP COLUMN import_key;
DROP TABLE imports;
