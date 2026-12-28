-- +goose Up

-- What an invoice is for: a month of an agreement, or its fixed price. It has
-- several if a client's agreements share it.
CREATE TABLE invoice_parts (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    invoice_id   bigint NOT NULL REFERENCES invoices ON DELETE CASCADE,
    position     integer NOT NULL,
    agreement_id bigint NOT NULL REFERENCES agreements,
    name         text NOT NULL, -- the agreement's, when it was drafted
    month        date CHECK (extract(day FROM month) = 1), -- null for a fixed price
    -- The window's month-by-month figures, so the invoice explains itself.
    statement    jsonb,
    -- When its charges were worked out, which for a month is when it was
    -- closed. Null keeps its place while the month is open again.
    drafted_at   timestamptz,
    live         boolean NOT NULL DEFAULT true, -- false once the invoice is void
    UNIQUE (id, invoice_id)
);
CREATE INDEX invoice_parts_invoice_idx ON invoice_parts (invoice_id);
CREATE INDEX invoice_parts_agreement_idx ON invoice_parts (agreement_id, month);

INSERT INTO invoice_parts (invoice_id, position, agreement_id, name, month, statement, drafted_at, live)
SELECT i.id, 0, i.agreement_id, a.name, i.month, i.statement,
    coalesce((SELECT x.closed_at FROM periods x WHERE x.agreement_id = i.agreement_id AND x.month = i.month AND i.status <> 'void'), i.created_at),
    i.status <> 'void'
FROM invoices i JOIN agreements a ON a.id = i.agreement_id ORDER BY i.id;

-- Each is on one invoice at a time.
CREATE UNIQUE INDEX invoice_parts_live_idx ON invoice_parts (agreement_id, coalesce(month, '0001-01-01')) WHERE live;

DROP INDEX invoices_month_idx;
ALTER TABLE invoices
    DROP COLUMN agreement_id,
    DROP COLUMN month,
    DROP COLUMN statement,
    ADD COLUMN note      text NOT NULL DEFAULT '', -- for the client, below the total
    ADD COLUMN in_portal boolean NOT NULL DEFAULT true,
    -- Whether new charges can join this draft, for a client with one invoice
    -- for everything.
    ADD COLUMN joins     boolean NOT NULL DEFAULT true,
    ADD COLUMN revision  integer NOT NULL DEFAULT 0, -- raised by each change to a draft
    ADD COLUMN voided_on date;
UPDATE invoices SET voided_on = issued_on WHERE status = 'void'; -- as near as is known

ALTER TABLE invoice_lines
    ADD COLUMN part_id        bigint, -- null for what a manager added
    ADD COLUMN kind           text NOT NULL DEFAULT 'charge' CHECK (kind IN ('charge', 'added', 'discount')),
    -- What a discount is meant to be: one or the other. Its amount is what it
    -- takes off, which is never more than there is.
    ADD COLUMN percent_bp     integer CHECK (percent_bp BETWEEN 1 AND 10000),
    ADD COLUMN discount_pence bigint CHECK (discount_pence >= 0);
UPDATE invoice_lines l SET part_id = p.id FROM invoice_parts p WHERE p.invoice_id = l.invoice_id AND l.amount_pence >= 0;
-- There are none of these, unless this was undone and is being done again.
UPDATE invoice_lines SET kind = 'discount', discount_pence = -amount_pence WHERE amount_pence < 0;
ALTER TABLE invoice_lines
    DROP CONSTRAINT invoice_lines_pkey,
    ADD COLUMN id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- Moving a part to another invoice takes its lines along.
    ADD FOREIGN KEY (part_id, invoice_id) REFERENCES invoice_parts (id, invoice_id) ON UPDATE CASCADE ON DELETE CASCADE,
    ADD CHECK ((kind = 'charge') = (part_id IS NOT NULL)),
    ADD CHECK ((kind = 'discount') = (num_nonnulls(percent_bp, discount_pence) = 1)),
    ADD CHECK (CASE kind WHEN 'discount' THEN amount_pence <= 0 ELSE amount_pence >= 0 END);
CREATE INDEX invoice_lines_invoice_idx ON invoice_lines (invoice_id);
CREATE INDEX invoice_lines_part_idx ON invoice_lines (part_id);

ALTER TABLE clients ADD COLUMN combine_invoices boolean NOT NULL DEFAULT false; -- one invoice for everything

-- +goose Down

-- An invoice for several agreements does not fit the old tables, nor does a
-- draft for a month that is open again. One that is hidden would show.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM invoice_parts GROUP BY invoice_id HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'some invoices are for several agreements, so this cannot be undone';
    END IF;
    IF EXISTS (SELECT 1 FROM invoice_parts WHERE drafted_at IS NULL) THEN
        RAISE EXCEPTION 'a draft invoice is waiting for a month to be closed, so this cannot be undone';
    END IF;
    IF EXISTS (SELECT 1 FROM invoices WHERE NOT in_portal AND status <> 'void') THEN
        RAISE EXCEPTION 'an invoice is hidden from the portal, so this cannot be undone';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE clients DROP COLUMN combine_invoices;
WITH numbered AS (
    SELECT id, row_number() OVER (PARTITION BY invoice_id
        ORDER BY CASE kind WHEN 'charge' THEN 0 WHEN 'added' THEN 1 ELSE 2 END, position, id) - 1 AS n
    FROM invoice_lines
)
UPDATE invoice_lines l SET position = numbered.n FROM numbered WHERE l.id = numbered.id;
DROP INDEX invoice_lines_invoice_idx;
ALTER TABLE invoice_lines DROP COLUMN id, DROP COLUMN part_id, DROP COLUMN kind, DROP COLUMN percent_bp, DROP COLUMN discount_pence;
ALTER TABLE invoice_lines ADD PRIMARY KEY (invoice_id, position);
ALTER TABLE invoices
    DROP COLUMN note, DROP COLUMN in_portal, DROP COLUMN joins, DROP COLUMN revision, DROP COLUMN voided_on,
    ADD COLUMN agreement_id bigint REFERENCES agreements,
    ADD COLUMN month date,
    ADD COLUMN statement jsonb;
UPDATE invoices i SET agreement_id = p.agreement_id, month = p.month, statement = p.statement
FROM invoice_parts p WHERE p.invoice_id = i.id;
ALTER TABLE invoices ALTER COLUMN agreement_id SET NOT NULL;
CREATE UNIQUE INDEX invoices_month_idx ON invoices (agreement_id, coalesce(month, '0001-01-01'))
    WHERE status <> 'void';
DROP TABLE invoice_parts;
