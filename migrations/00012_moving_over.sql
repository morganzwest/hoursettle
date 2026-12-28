-- +goose Up

-- The first month that Hoursettle invoices, for an agreement that was already
-- running. Hours in the months before still count, and nothing is charged for
-- those months here. Null means from the start.
ALTER TABLE agreements ADD COLUMN invoiced_from date CHECK (extract(day FROM invoiced_from) = 1);

-- For time that was imported as already billed. It counts towards its project's
-- agreement while its month is one that was invoiced elsewhere, and otherwise
-- not, however often either changes. Changing it by hand clears this.
ALTER TABLE time_entries ADD COLUMN billed_before boolean NOT NULL DEFAULT false;
CREATE INDEX time_entries_billed_idx ON time_entries (project_id) WHERE billed_before;

-- Time that was waived in a month which has been opened again, to offer when it
-- is next closed.
CREATE TABLE past_waivers (
    agreement_id bigint NOT NULL REFERENCES agreements ON DELETE CASCADE,
    month        date NOT NULL,
    minutes      bigint NOT NULL CHECK (minutes > 0),
    reason       text NOT NULL,
    PRIMARY KEY (agreement_id, month)
);

-- +goose Down
DROP TABLE past_waivers;
ALTER TABLE time_entries DROP COLUMN billed_before;
ALTER TABLE agreements DROP COLUMN invoiced_from;
