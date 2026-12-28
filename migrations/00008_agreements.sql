-- +goose Up

-- Prepaid hours: blocks that are bought, and used up by time.
ALTER TABLE agreements DROP CONSTRAINT agreements_kind_check;
ALTER TABLE agreements ADD CONSTRAINT agreements_kind_check
    CHECK (kind IN ('payg', 'retainer', 'monthly', 'rollover', 'averaged', 'fixed', 'prepaid'));

-- An agreement has one invoice for each month, but any number of top-ups.
ALTER TABLE invoice_parts ADD COLUMN IF NOT EXISTS top_up boolean NOT NULL DEFAULT false;
DROP INDEX invoice_parts_live_idx;
CREATE UNIQUE INDEX invoice_parts_live_idx ON invoice_parts (agreement_id, coalesce(month, '0001-01-01'))
    WHERE live AND NOT top_up;

-- One whose invoice was voided no longer counts, but stays for the record.
CREATE TABLE hour_blocks (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agreement_id bigint NOT NULL REFERENCES agreements ON DELETE CASCADE,
    minutes      bigint NOT NULL CHECK (minutes > 0),
    price_pence  bigint NOT NULL CHECK (price_pence >= 0),
    starts_on    date NOT NULL,
    expires_on   date CHECK (expires_on >= starts_on), -- the last day to use them
    invoice_id   bigint UNIQUE REFERENCES invoices, -- null if there was nothing to pay
    created_at   timestamptz NOT NULL
);
CREATE INDEX hour_blocks_agreement_idx ON hour_blocks (agreement_id);

-- Which thresholds an agreement's hours have passed, and who was told. The
-- period is a run of months or a top-up: internal/app/alerts.go names them.
CREATE TABLE hour_alerts (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agreement_id bigint NOT NULL REFERENCES agreements ON DELETE CASCADE,
    period       text NOT NULL,
    audience     text NOT NULL CHECK (audience IN ('staff', 'client')),
    threshold    integer NOT NULL CHECK (threshold > 0), -- percent of the hours
    state        text NOT NULL CHECK (state IN ('waiting', 'sent', 'skipped')),
    due_at       timestamptz NOT NULL,
    created_at   timestamptz NOT NULL,
    UNIQUE (agreement_id, period, audience, threshold)
);
CREATE UNIQUE INDEX hour_alerts_waiting_idx ON hour_alerts (agreement_id, period, audience) WHERE state = 'waiting';

ALTER TABLE emails ADD COLUMN alert_id bigint REFERENCES hour_alerts ON DELETE SET NULL;
CREATE UNIQUE INDEX emails_alert_idx ON emails (alert_id, lower(recipient)) WHERE alert_id IS NOT NULL;

ALTER TABLE email_settings
    ADD COLUMN staff_alerts  boolean NOT NULL DEFAULT true,
    ADD COLUMN client_alerts boolean NOT NULL DEFAULT false,
    ADD COLUMN alert_note    text NOT NULL DEFAULT ''; -- added to those for clients
ALTER TABLE clients ADD COLUMN alerts_paused boolean NOT NULL DEFAULT false;

-- Until an agreement that was already here has been looked at once, whatever
-- it has used is old news.
ALTER TABLE agreements ADD COLUMN alerts_ready boolean NOT NULL DEFAULT true;
UPDATE agreements SET alerts_ready = false;

-- The agreement that this one took over from. Its projects belong to this one
-- now, but time worked before this one starts is still for that.
-- replaced_end is the end date that one had before, to go back to if this is
-- deleted.
ALTER TABLE agreements
    ADD COLUMN replaces_id  bigint UNIQUE REFERENCES agreements ON DELETE SET NULL,
    ADD COLUMN replaced_end date;

-- Late time could be left counting after the end of its agreement, which then
-- could not be worked out. It counts in the final month, unless that is closed.
UPDATE time_entries t SET counts_in = date_trunc('month', a.end_date)::date
FROM agreements a WHERE a.id = t.agreement_id AND t.counts_in > a.end_date
    AND NOT EXISTS (SELECT 1 FROM periods p WHERE p.agreement_id = a.id AND p.month >= date_trunc('month', a.end_date)::date);

-- +goose Down
DELETE FROM emails WHERE kind IN ('hours', 'hours-client');
ALTER TABLE agreements DROP COLUMN alerts_ready, DROP COLUMN replaces_id, DROP COLUMN replaced_end;
ALTER TABLE clients DROP COLUMN alerts_paused;
ALTER TABLE email_settings DROP COLUMN staff_alerts, DROP COLUMN client_alerts, DROP COLUMN alert_note;
ALTER TABLE emails DROP COLUMN alert_id;
DROP TABLE hour_alerts, hour_blocks;
-- The version before this has no prepaid hours. What is left of them is an
-- agreement without a fee, and invoices, which have to be kept. So top_up
-- stays too, with the index that allows several for one agreement.
UPDATE agreements SET kind = 'payg' WHERE kind = 'prepaid';
ALTER TABLE agreements DROP CONSTRAINT agreements_kind_check;
ALTER TABLE agreements ADD CONSTRAINT agreements_kind_check
    CHECK (kind IN ('payg', 'retainer', 'monthly', 'rollover', 'averaged', 'fixed'));
