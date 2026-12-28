-- +goose Up

-- Extra hours that clients were asked for, and what they said. Nothing here is
-- ever deleted, and names are copied because contacts can be.
CREATE TABLE extra_requests (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agreement_id      bigint NOT NULL REFERENCES agreements,
    first_month       date NOT NULL CHECK (extract(day FROM first_month) = 1), -- of the period they are for
    last_month        date NOT NULL CHECK (extract(day FROM last_month) = 1),
    minutes           bigint NOT NULL CHECK (minutes > 0),
    included_minutes  bigint NOT NULL CHECK (included_minutes >= 0), -- in the period, when they were asked
    rate_pence        bigint NOT NULL CHECK (rate_pence > 0), -- an hour
    message           text NOT NULL,
    status            text NOT NULL DEFAULT 'waiting'
        CHECK (status IN ('waiting', 'agreed', 'declined', 'withdrawn', 'closed')), -- closed: the period was, first
    asked_by          bigint NOT NULL REFERENCES users,
    asked_by_name     text NOT NULL,
    asked_at          timestamptz NOT NULL,
    answered_by_name  text NOT NULL DEFAULT '',
    answered_by_email text NOT NULL DEFAULT '',
    note              text NOT NULL DEFAULT '', -- the client's
    ended_at          timestamptz, -- when it stopped waiting
    CHECK ((status = 'waiting') = (ended_at IS NULL)),
    CHECK ((status IN ('agreed', 'declined')) = (answered_by_name <> ''))
);
CREATE INDEX extra_requests_agreement_idx ON extra_requests (agreement_id, id);
CREATE UNIQUE INDEX extra_requests_waiting_idx ON extra_requests (agreement_id) WHERE status = 'waiting';

ALTER TABLE emails ADD COLUMN request_id bigint REFERENCES extra_requests;
CREATE INDEX emails_request_idx ON emails (request_id) WHERE request_id IS NOT NULL;

-- The company's own Stripe account. Off until an admin sets it up.
CREATE TABLE stripe_settings (
    only_row       boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    enabled        boolean NOT NULL DEFAULT false,
    api_key        bytea, -- encrypted
    webhook_secret bytea, -- encrypted
    key_hint       text NOT NULL DEFAULT '', -- the key's last characters
    live           boolean NOT NULL DEFAULT false, -- a test key offers nothing to clients
    heard_at       timestamptz, -- when Stripe last sent a message with a good signature
    problem        text NOT NULL DEFAULT '',
    -- Marks what this copy of Hoursettle asked for, as the account may be used
    -- for other things too.
    installation   uuid NOT NULL DEFAULT gen_random_uuid(),
    CHECK (NOT enabled OR (api_key IS NOT NULL AND webhook_secret IS NOT NULL))
);
INSERT INTO stripe_settings DEFAULT VALUES;

-- One for each payment page opened in Stripe. A status only moves forward, and
-- "paid" is final: see internal/app/payments.go.
CREATE TABLE payments (
    id              uuid PRIMARY KEY,
    invoice_id      bigint REFERENCES invoices, -- null if a restored backup had forgotten it
    session_id      text UNIQUE, -- Stripe's name for the page
    status          text NOT NULL CHECK (status IN ('creating', 'open', 'processing', 'closed', 'failed', 'paid')),
    amount_pence    bigint NOT NULL,
    opened_by_name  text NOT NULL DEFAULT '',
    opened_by_email text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL,
    expires_at      timestamptz NOT NULL,
    processing_at   timestamptz, -- when a slow payment set off
    finished_at     timestamptz,
    next_check_at   timestamptz NOT NULL, -- when to ask Stripe about it
    checks_failed   integer NOT NULL DEFAULT 0,
    -- What Stripe said arrived.
    received        bigint,
    currency        text NOT NULL DEFAULT '',
    reference       text NOT NULL DEFAULT '',
    payer_email     text NOT NULL DEFAULT '',
    -- Why a manager should look at it: see internal/app/payments.go.
    problem         text NOT NULL DEFAULT '',
    dealt_with_at   timestamptz,
    dealt_with_by   text NOT NULL DEFAULT '',
    -- Somebody has marked the invoice as not paid since, as after a refund.
    undone          boolean NOT NULL DEFAULT false
);
CREATE INDEX payments_invoice_idx ON payments (invoice_id);
-- One page at a time for each invoice.
CREATE UNIQUE INDEX payments_active_idx ON payments (invoice_id) WHERE status IN ('creating', 'open', 'processing');
CREATE INDEX payments_problem_idx ON payments (created_at) WHERE problem <> '' AND dealt_with_at IS NULL;

-- What an hour of each person's time costs the company, from a date until the
-- next one. This is pay information: only admins may see it.
CREATE TABLE person_costs (
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    from_date  date NOT NULL,
    hour_pence bigint NOT NULL CHECK (hour_pence >= 0),
    PRIMARY KEY (user_id, from_date)
);

-- +goose Down
DROP TABLE person_costs, payments, stripe_settings;
DELETE FROM emails WHERE request_id IS NOT NULL;
ALTER TABLE emails DROP COLUMN request_id;
DROP TABLE extra_requests;
