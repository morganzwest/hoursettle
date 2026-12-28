-- +goose Up

-- What an invoice needs for a business to pay it and an accountant to file it.
ALTER TABLE settings
    ADD COLUMN company_number text NOT NULL DEFAULT '',
    ADD COLUMN tax_number     text NOT NULL DEFAULT '';
ALTER TABLE clients
    ADD COLUMN reference    text NOT NULL DEFAULT '', -- their purchase order, printed on invoices
    ADD COLUMN payment_days integer CHECK (payment_days BETWEEN 0 AND 365); -- null uses the company's
ALTER TABLE invoices
    ADD COLUMN seller_company_number text NOT NULL DEFAULT '',
    ADD COLUMN seller_tax_number     text NOT NULL DEFAULT '',
    ADD COLUMN buyer_reference       text NOT NULL DEFAULT '',
    ADD COLUMN paid_on               date;

-- Who changed what. Rows are only ever added. The name is kept with each one,
-- so the record still reads properly if a person is renamed.
CREATE TABLE events (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at       timestamptz NOT NULL,
    actor_id bigint REFERENCES users ON DELETE SET NULL, -- null for the server or an identity provider
    actor    text NOT NULL,
    area     text NOT NULL,
    summary  text NOT NULL
);
CREATE INDEX events_area_idx ON events (area, id);

-- For reports and dashboards over years of time.
CREATE INDEX time_entries_day_idx ON time_entries (worked_on);
CREATE INDEX time_entries_project_idx ON time_entries (project_id, worked_on);
CREATE INDEX invoices_client_idx ON invoices (client_id);

-- +goose Down
DROP INDEX invoices_client_idx, time_entries_project_idx, time_entries_day_idx;
DROP TABLE events;
ALTER TABLE invoices DROP COLUMN paid_on, DROP COLUMN buyer_reference, DROP COLUMN seller_tax_number, DROP COLUMN seller_company_number;
ALTER TABLE clients DROP COLUMN payment_days, DROP COLUMN reference;
ALTER TABLE settings DROP COLUMN tax_number, DROP COLUMN company_number;
