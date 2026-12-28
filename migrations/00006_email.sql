-- +goose Up

-- The company's mail server, and how it uses it. Off until an admin sets it up.
CREATE TABLE email_settings (
    only_row       boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    enabled        boolean NOT NULL DEFAULT false,
    host           text NOT NULL DEFAULT '',
    port           integer NOT NULL DEFAULT 587 CHECK (port BETWEEN 1 AND 65535),
    security       text NOT NULL DEFAULT 'starttls' CHECK (security IN ('starttls', 'tls', 'none')),
    username       text NOT NULL DEFAULT '',
    password       bytea, -- encrypted, for the server and username above only
    from_name      text NOT NULL DEFAULT '',
    from_address   text NOT NULL DEFAULT '',
    reply_to       text NOT NULL DEFAULT '',
    copy_to        text NOT NULL DEFAULT '', -- gets a copy of invoices and reminders
    reminders      boolean NOT NULL DEFAULT false, -- about late invoices
    reminder_days  integer[] NOT NULL DEFAULT '{3,10,21}', -- after the due date, in order
    reminder_note  text NOT NULL DEFAULT '',
    reminders_from date, -- those due before this are left out
    held           boolean NOT NULL DEFAULT false, -- the server was started without email
    -- While the server cannot be used, everything waits until retry_at.
    problem        text NOT NULL DEFAULT '',
    retry_at       timestamptz
);
INSERT INTO email_settings DEFAULT VALUES;

-- Mail to send, and what became of it. Each row goes to one address.
CREATE TABLE emails (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind         text NOT NULL, -- internal/app/email.go lists them
    recipient    text NOT NULL,
    is_copy      boolean NOT NULL DEFAULT false, -- for the company's own records
    invoice_id   bigint REFERENCES invoices ON DELETE CASCADE,
    reminder_day integer, -- which reminder
    note         text NOT NULL DEFAULT '', -- what a manager wrote
    secret       bytea, -- the link's secret, encrypted, until it is sent or fails
    link_hash    bytea, -- to check that the link still works
    status       text NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'failed', 'cancelled')),
    attempts     integer NOT NULL DEFAULT 0,
    next_at      timestamptz NOT NULL,
    problem      text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL,
    first_at     timestamptz NOT NULL, -- before created_at if it was sent again while waiting
    sent_at      timestamptz,
    CHECK (secret IS NULL OR status = 'waiting')
);
CREATE INDEX emails_waiting_idx ON emails (next_at) WHERE status = 'waiting';
CREATE INDEX emails_invoice_idx ON emails (invoice_id);
CREATE INDEX emails_link_idx ON emails (link_hash);
CREATE INDEX emails_recipient_idx ON emails (lower(recipient), created_at);
-- Clicking twice sends it once.
CREATE UNIQUE INDEX emails_once_idx ON emails (invoice_id, kind, lower(recipient)) WHERE status = 'waiting' AND invoice_id IS NOT NULL;

-- Which reminders an invoice has had: each once, and never two in a day.
CREATE TABLE invoice_reminders (
    invoice_id bigint NOT NULL REFERENCES invoices ON DELETE CASCADE,
    day        integer NOT NULL,
    sent_on    date NOT NULL,
    PRIMARY KEY (invoice_id, day),
    UNIQUE (invoice_id, sent_on)
);

-- "From" is when they started again, so that those missed are left out.
ALTER TABLE invoices
    ADD COLUMN reminders_stopped boolean NOT NULL DEFAULT false,
    ADD COLUMN reminders_from date;
ALTER TABLE clients
    ADD COLUMN invoice_email text NOT NULL DEFAULT '',
    ADD COLUMN reminders_paused boolean NOT NULL DEFAULT false,
    ADD COLUMN reminders_from date;

-- Links that contacts asked for, so that asking cancels neither an invite nor
-- the link before.
CREATE TABLE contact_resets (
    link_hash  bytea PRIMARY KEY,
    contact_id bigint NOT NULL REFERENCES contacts ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX contact_resets_contact_idx ON contact_resets (contact_id);

-- +goose Down
DROP TABLE contact_resets;
ALTER TABLE clients DROP COLUMN invoice_email, DROP COLUMN reminders_paused, DROP COLUMN reminders_from;
ALTER TABLE invoices DROP COLUMN reminders_stopped, DROP COLUMN reminders_from;
DROP TABLE invoice_reminders, emails, email_settings;
