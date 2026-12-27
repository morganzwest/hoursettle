-- +goose Up

-- Durations are whole minutes and money is whole pence throughout. Columns
-- named "month" hold the first day of that month.

CREATE TABLE settings (
    only_row        boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    company_name    text NOT NULL,
    address         text NOT NULL DEFAULT '',
    payment_details text NOT NULL DEFAULT '',
    payment_days    integer NOT NULL DEFAULT 30 CHECK (payment_days BETWEEN 0 AND 365),
    tax_label       text NOT NULL DEFAULT 'VAT',
    tax_rate_bp     integer NOT NULL DEFAULT 0 CHECK (tax_rate_bp BETWEEN 0 AND 10000),
    next_invoice    integer NOT NULL DEFAULT 1 CHECK (next_invoice > 0)
);

CREATE TABLE users (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email           text NOT NULL,
    name            text NOT NULL,
    password_hash   text NOT NULL,
    role            text NOT NULL CHECK (role IN ('member', 'manager')),
    active          boolean NOT NULL DEFAULT true,
    -- Raised to sign the user out everywhere.
    session_version integer NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_idx ON users (lower(email));

CREATE TABLE sessions (
    token  text PRIMARY KEY,
    data   bytea NOT NULL,
    expiry timestamptz NOT NULL
);
CREATE INDEX sessions_expiry_idx ON sessions (expiry);

-- One-time links: an invite creates a user, a reset changes a password.
CREATE TABLE links (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    token_hash bytea NOT NULL UNIQUE,
    email      text NOT NULL,
    role       text NOT NULL CHECK (role IN ('member', 'manager')),
    user_id    bigint REFERENCES users ON DELETE CASCADE, -- set for a reset
    expires_at timestamptz NOT NULL
);

CREATE TABLE clients (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name          text NOT NULL,
    contact_name  text NOT NULL DEFAULT '',
    contact_email text NOT NULL DEFAULT '',
    address       text NOT NULL DEFAULT '',
    active        boolean NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX clients_name_idx ON clients (lower(name));

CREATE TABLE agreements (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    client_id         bigint NOT NULL REFERENCES clients,
    name              text NOT NULL,
    kind              text NOT NULL CHECK (kind IN ('payg', 'retainer', 'monthly', 'rollover', 'averaged', 'fixed')),
    start_date        date NOT NULL,
    end_date          date CHECK (end_date >= start_date),
    window_months     integer NOT NULL CHECK (window_months BETWEEN 1 AND 12),
    bill_overage      boolean NOT NULL,
    carry_unused      boolean NOT NULL,
    carry_cap_minutes bigint CHECK (carry_cap_minutes >= 0),
    -- For a fixed-price project only.
    fixed_fee_pence   bigint CHECK (fixed_fee_pence >= 0),
    estimate_minutes  bigint CHECK (estimate_minutes >= 0),
    CHECK ((kind = 'fixed') = (fixed_fee_pence IS NOT NULL))
);
CREATE INDEX agreements_client_idx ON agreements (client_id);

CREATE TABLE agreement_terms (
    agreement_id       bigint NOT NULL REFERENCES agreements ON DELETE CASCADE,
    from_date          date NOT NULL,
    monthly_fee_pence  bigint NOT NULL CHECK (monthly_fee_pence >= 0),
    allowance_minutes  bigint NOT NULL CHECK (allowance_minutes >= 0),
    overage_rate_pence bigint NOT NULL CHECK (overage_rate_pence >= 0),
    PRIMARY KEY (agreement_id, from_date)
);

CREATE TABLE allowance_overrides (
    agreement_id bigint NOT NULL REFERENCES agreements ON DELETE CASCADE,
    month        date NOT NULL CHECK (extract(day FROM month) = 1),
    minutes      bigint NOT NULL CHECK (minutes >= 0),
    PRIMARY KEY (agreement_id, month)
);

CREATE TABLE projects (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name         text NOT NULL,
    client_id    bigint REFERENCES clients,    -- null for internal work
    agreement_id bigint REFERENCES agreements, -- null means time is never billable
    active       boolean NOT NULL DEFAULT true,
    CHECK (agreement_id IS NULL OR client_id IS NOT NULL)
);

CREATE TABLE project_members (
    project_id bigint NOT NULL REFERENCES projects ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    PRIMARY KEY (project_id, user_id)
);
CREATE INDEX project_members_user_idx ON project_members (user_id);

CREATE TABLE time_entries (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users,
    project_id   bigint NOT NULL REFERENCES projects,
    -- The agreement charged. Billable time has one, other time does not. It is
    -- kept here so moving a project does not rewrite past bills.
    agreement_id bigint REFERENCES agreements,
    worked_on    date NOT NULL,
    -- The month it counts in: later than worked_on if that month was closed.
    counts_in    date NOT NULL CHECK (extract(day FROM counts_in) = 1),
    minutes      bigint NOT NULL CHECK (minutes BETWEEN 1 AND 1440),
    description  text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX time_entries_user_idx ON time_entries (user_id, worked_on);
CREATE INDEX time_entries_agreement_idx ON time_entries (agreement_id, counts_in);

-- A row here means the month is closed and its time is locked.
CREATE TABLE periods (
    agreement_id      bigint NOT NULL REFERENCES agreements,
    month             date NOT NULL CHECK (extract(day FROM month) = 1),
    fee_pence         bigint NOT NULL,
    allowed_minutes   bigint NOT NULL,
    used_minutes      bigint NOT NULL,
    balance_minutes   bigint NOT NULL,
    closed_by         bigint NOT NULL REFERENCES users,
    closed_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agreement_id, month)
);

-- One per finished window, stored with the month that closed it.
CREATE TABLE settlements (
    agreement_id        bigint NOT NULL,
    month               date NOT NULL,
    first_month         date NOT NULL,
    balance_minutes     bigint NOT NULL,
    billed_minutes      bigint NOT NULL,
    waived_minutes      bigint NOT NULL DEFAULT 0,
    waived_reason       text NOT NULL DEFAULT '',
    rate_pence          bigint NOT NULL,
    amount_pence        bigint NOT NULL,
    absorbed_minutes    bigint NOT NULL,
    expired_minutes     bigint NOT NULL,
    carried_out_minutes bigint NOT NULL,
    PRIMARY KEY (agreement_id, month),
    FOREIGN KEY (agreement_id, month) REFERENCES periods ON DELETE CASCADE,
    CHECK (waived_minutes >= 0 AND (waived_minutes = 0 OR waived_reason <> ''))
);

CREATE TABLE invoices (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    client_id       bigint NOT NULL REFERENCES clients,
    agreement_id    bigint NOT NULL REFERENCES agreements,
    month           date, -- null for a fixed-price project
    status          text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'issued', 'paid', 'void')),
    number          integer UNIQUE,
    issued_on       date,
    due_on          date,
    -- Copied from settings and the client, and fixed once issued.
    seller_name     text NOT NULL,
    seller_address  text NOT NULL,
    payment_details text NOT NULL,
    buyer_name      text NOT NULL,
    buyer_contact   text NOT NULL,
    buyer_address   text NOT NULL,
    tax_label       text NOT NULL,
    tax_rate_bp     integer NOT NULL,
    -- The window's month-by-month figures, so the invoice explains itself.
    statement       jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'draft') = (number IS NULL))
);
CREATE UNIQUE INDEX invoices_month_idx ON invoices (agreement_id, coalesce(month, '0001-01-01'))
    WHERE status <> 'void';

CREATE TABLE invoice_lines (
    invoice_id   bigint NOT NULL REFERENCES invoices ON DELETE CASCADE,
    position     integer NOT NULL,
    description  text NOT NULL,
    amount_pence bigint NOT NULL,
    PRIMARY KEY (invoice_id, position)
);

-- +goose Down
DROP TABLE invoice_lines, invoices, settlements, periods, time_entries, project_members, projects,
    allowance_overrides, agreement_terms, agreements, clients, links, sessions, users, settings;
