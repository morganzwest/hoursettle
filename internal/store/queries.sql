-- Settings

-- name: GetSettings :one
SELECT * FROM settings;

-- name: CreateSettings :exec
INSERT INTO settings (company_name) VALUES ($1);

-- name: UpdateSettings :exec
UPDATE settings SET company_name = $1, address = $2, payment_details = $3, payment_days = $4,
    tax_label = $5, tax_rate_bp = $6;

-- name: TakeInvoiceNumber :one
UPDATE settings SET next_invoice = next_invoice + 1 RETURNING (next_invoice - 1)::integer AS number;

-- Users

-- name: LockUsers :exec
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;

-- name: CountUsers :one
SELECT count(*) FROM users;

-- name: CountManagers :one
SELECT count(*) FROM users WHERE role = 'manager' AND active;

-- name: CreateUser :one
INSERT INTO users (email, name, password_hash, role) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE lower(email) = lower($1);

-- name: ListUsers :many
SELECT * FROM users ORDER BY active DESC, lower(name), id;

-- name: UpdateUserAccess :exec
UPDATE users SET role = $2, active = $3,
    session_version = session_version + CASE WHEN active AND NOT $3 THEN 1 ELSE 0 END
WHERE id = $1;

-- name: SetPassword :exec
UPDATE users SET password_hash = $2, session_version = session_version + 1 WHERE id = $1;

-- Links

-- name: CreateLink :exec
INSERT INTO links (token_hash, email, role, user_id, expires_at) VALUES ($1, $2, $3, $4, $5);

-- name: GetLink :one
SELECT * FROM links WHERE token_hash = $1 AND expires_at > $2;

-- name: TakeLink :one
DELETE FROM links WHERE token_hash = $1 AND expires_at > $2 RETURNING *;

-- name: ListInvites :many
SELECT id, email, role, expires_at FROM links WHERE user_id IS NULL AND expires_at > $1 ORDER BY lower(email);

-- name: DeleteInvite :execrows
DELETE FROM links WHERE id = $1 AND user_id IS NULL;

-- name: DeleteLinksFor :exec
DELETE FROM links WHERE lower(email) = lower($1);

-- Clients

-- name: ListClients :many
SELECT * FROM clients ORDER BY active DESC, lower(name);

-- name: GetClient :one
SELECT * FROM clients WHERE id = $1;

-- name: CreateClient :one
INSERT INTO clients (name, contact_name, contact_email, address) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: UpdateClient :execrows
UPDATE clients SET name = $2, contact_name = $3, contact_email = $4, address = $5, active = $6 WHERE id = $1;

-- Agreements

-- name: ListAgreements :many
SELECT sqlc.embed(a), c.name AS client_name
FROM agreements a JOIN clients c ON c.id = a.client_id
ORDER BY lower(c.name), a.start_date, a.id;

-- name: GetAgreement :one
SELECT sqlc.embed(a), c.name AS client_name
FROM agreements a JOIN clients c ON c.id = a.client_id
WHERE a.id = $1;

-- name: LockAgreement :one
SELECT id FROM agreements WHERE id = $1 FOR UPDATE;

-- name: CreateAgreement :one
INSERT INTO agreements (client_id, name, kind, start_date, end_date, window_months, bill_overage,
    carry_unused, carry_cap_minutes, fixed_fee_pence, estimate_minutes)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id;

-- name: SetAgreementEnd :exec
UPDATE agreements SET end_date = $2 WHERE id = $1;

-- name: ListTerms :many
SELECT * FROM agreement_terms WHERE agreement_id = $1 ORDER BY from_date;

-- name: PutTerms :exec
INSERT INTO agreement_terms (agreement_id, from_date, monthly_fee_pence, allowance_minutes, overage_rate_pence)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (agreement_id, from_date) DO UPDATE SET monthly_fee_pence = excluded.monthly_fee_pence,
    allowance_minutes = excluded.allowance_minutes, overage_rate_pence = excluded.overage_rate_pence;

-- name: ListOverrides :many
SELECT * FROM allowance_overrides WHERE agreement_id = $1 ORDER BY month;

-- name: PutOverride :exec
INSERT INTO allowance_overrides (agreement_id, month, minutes) VALUES ($1, $2, $3)
ON CONFLICT (agreement_id, month) DO UPDATE SET minutes = excluded.minutes;

-- name: DeleteOverride :exec
DELETE FROM allowance_overrides WHERE agreement_id = $1 AND month = $2;

-- name: UsedByMonth :many
SELECT counts_in, sum(minutes)::bigint AS minutes
FROM time_entries WHERE agreement_id = $1 GROUP BY counts_in;

-- name: LastWorkedOn :one
SELECT max(worked_on)::date AS worked_on FROM time_entries WHERE agreement_id = $1 HAVING count(*) > 0;

-- Projects

-- name: ListProjects :many
SELECT p.*, coalesce(c.name, '') AS client_name, coalesce(a.name, '') AS agreement_name,
    coalesce((SELECT array_agg(m.user_id ORDER BY m.user_id) FROM project_members m WHERE m.project_id = p.id), '{}')::bigint[] AS member_ids
FROM projects p
LEFT JOIN clients c ON c.id = p.client_id
LEFT JOIN agreements a ON a.id = p.agreement_id
WHERE sqlc.narg(member_id)::bigint IS NULL
   OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.user_id = sqlc.narg(member_id))
ORDER BY p.active DESC, lower(coalesce(c.name, '')), lower(p.name), p.id;

-- name: GetProject :one
SELECT * FROM projects WHERE id = $1;

-- name: CreateProject :one
INSERT INTO projects (name, client_id, agreement_id) VALUES ($1, $2, $3) RETURNING id;

-- name: UpdateProject :exec
UPDATE projects SET name = $2, agreement_id = $3, active = $4 WHERE id = $1;

-- name: ClearProjectMembers :exec
DELETE FROM project_members WHERE project_id = $1;

-- name: AddProjectMembers :exec
INSERT INTO project_members (project_id, user_id)
SELECT sqlc.arg(project_id), id FROM users WHERE id = ANY(sqlc.arg(user_ids)::bigint[]);

-- name: IsProjectMember :one
SELECT EXISTS (SELECT 1 FROM project_members WHERE project_id = $1 AND user_id = $2);

-- Time

-- name: ListTime :many
SELECT t.*, u.name AS user_name, p.name AS project_name, coalesce(c.name, '') AS client_name,
    EXISTS (SELECT 1 FROM periods x WHERE x.agreement_id = t.agreement_id AND x.month = t.counts_in) AS locked
FROM time_entries t
JOIN users u ON u.id = t.user_id
JOIN projects p ON p.id = t.project_id
LEFT JOIN clients c ON c.id = p.client_id
WHERE t.worked_on BETWEEN sqlc.arg(from_date) AND sqlc.arg(to_date)
  AND (sqlc.narg(user_id)::bigint IS NULL OR t.user_id = sqlc.narg(user_id))
ORDER BY t.worked_on DESC, t.id DESC;

-- name: ListTimeForMonth :many
SELECT t.*, u.name AS user_name, p.name AS project_name
FROM time_entries t
JOIN users u ON u.id = t.user_id
JOIN projects p ON p.id = t.project_id
WHERE t.agreement_id = $1 AND t.counts_in = $2
ORDER BY t.worked_on, t.id;

-- name: GetTime :one
SELECT * FROM time_entries WHERE id = $1 FOR UPDATE;

-- name: CreateTime :one
INSERT INTO time_entries (user_id, project_id, agreement_id, worked_on, counts_in, minutes, description)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: UpdateTime :exec
UPDATE time_entries SET project_id = $2, agreement_id = $3, worked_on = $4, counts_in = $5, minutes = $6,
    description = $7
WHERE id = $1;

-- name: DeleteTime :exec
DELETE FROM time_entries WHERE id = $1;

-- Month end

-- name: LastClosedMonth :one
SELECT month FROM periods WHERE agreement_id = $1 ORDER BY month DESC LIMIT 1;

-- name: CreatePeriod :exec
INSERT INTO periods (agreement_id, month, fee_pence, allowed_minutes, used_minutes, balance_minutes, closed_by)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: DeletePeriod :exec
DELETE FROM periods WHERE agreement_id = $1 AND month = $2;

-- name: CreateSettlement :exec
INSERT INTO settlements (agreement_id, month, first_month, balance_minutes, billed_minutes, waived_minutes,
    waived_reason, rate_pence, amount_pence, absorbed_minutes, expired_minutes, carried_out_minutes)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: ListSettlements :many
SELECT * FROM settlements WHERE agreement_id = $1 ORDER BY month;

-- Invoices

-- name: CreateInvoice :one
INSERT INTO invoices (client_id, agreement_id, month, seller_name, seller_address, payment_details,
    buyer_name, buyer_contact, buyer_address, tax_label, tax_rate_bp, statement)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id;

-- name: CreateInvoiceLine :exec
INSERT INTO invoice_lines (invoice_id, position, description, amount_pence) VALUES ($1, $2, $3, $4);

-- name: ListInvoices :many
SELECT i.id, i.status, i.number, i.month, i.issued_on, i.due_on, i.tax_rate_bp, i.buyer_name,
    a.name AS agreement_name,
    coalesce((SELECT sum(l.amount_pence) FROM invoice_lines l WHERE l.invoice_id = i.id), 0)::bigint AS subtotal_pence
FROM invoices i JOIN agreements a ON a.id = i.agreement_id
ORDER BY i.number DESC NULLS FIRST, i.id DESC;

-- name: GetInvoice :one
SELECT * FROM invoices WHERE id = $1;

-- name: LockInvoice :one
SELECT * FROM invoices WHERE id = $1 FOR UPDATE;

-- name: ListInvoiceLines :many
SELECT * FROM invoice_lines WHERE invoice_id = $1 ORDER BY position;

-- name: GetLiveInvoice :one
SELECT * FROM invoices
WHERE agreement_id = $1 AND month IS NOT DISTINCT FROM sqlc.narg(month)::date AND status <> 'void';

-- name: IssueInvoice :exec
UPDATE invoices SET status = 'issued', number = $2, issued_on = $3, due_on = $4, seller_name = $5,
    seller_address = $6, payment_details = $7, buyer_name = $8, buyer_contact = $9, buyer_address = $10,
    tax_label = $11, tax_rate_bp = $12
WHERE id = $1;

-- name: SetInvoiceStatus :exec
UPDATE invoices SET status = $2 WHERE id = $1;

-- name: DeleteInvoice :exec
DELETE FROM invoices WHERE id = $1;

-- name: DeleteAgreement :exec
DELETE FROM agreements WHERE id = $1;
