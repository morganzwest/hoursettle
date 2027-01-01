-- Settings

-- name: GetSettings :one
SELECT * FROM settings;

-- name: CreateSettings :exec
INSERT INTO settings (company_name) VALUES ($1);

-- name: UpdateSettings :exec
UPDATE settings SET company_name = $1, address = $2, payment_details = $3, payment_days = $4,
    tax_label = $5, tax_rate_bp = $6, company_number = $7, tax_number = $8, next_invoice = $9;

-- name: LockSettings :one
SELECT * FROM settings FOR UPDATE;

-- name: LastInvoiceNumber :one
SELECT coalesce(max(number), 0)::integer AS number FROM invoices;

-- name: TakeInvoiceNumber :one
UPDATE settings SET next_invoice = next_invoice + 1 RETURNING (next_invoice - 1)::integer AS number;

-- Users

-- name: LockUsers :exec
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;

-- name: CountUsers :one
SELECT count(*) FROM users;

-- name: CountAdmins :one
SELECT count(*) FROM users WHERE role = 'admin' AND active;

-- name: CreateUser :one
INSERT INTO users (email, name, password_hash, role, created_at) VALUES ($1, $2, $3, $4, $5) RETURNING *;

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

-- name: GetUserByHandle :one
SELECT * FROM users WHERE handle = $1;

-- name: SignOutEverywhere :exec
UPDATE users SET session_version = session_version + 1 WHERE id = $1;

-- name: SetPassword :exec
UPDATE users SET password_hash = $2, session_version = session_version + 1 WHERE id = $1;

-- Links

-- name: CreateLink :exec
INSERT INTO links (token_hash, email, role, user_id, expires_at, team_id) VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetLink :one
SELECT * FROM links WHERE token_hash = $1 AND expires_at > $2;

-- name: TakeLink :one
DELETE FROM links WHERE token_hash = $1 AND expires_at > $2 RETURNING *;

-- name: ListInvites :many
SELECT l.id, l.email, l.role, l.expires_at, coalesce(t.name, '') AS team, coalesce(e.status, '') AS email_status,
    coalesce(e.problem, '') AS email_problem
FROM links l LEFT JOIN teams t ON t.id = l.team_id LEFT JOIN emails e ON e.link_hash = l.token_hash
WHERE l.user_id IS NULL AND l.expires_at > $1 ORDER BY lower(l.email);

-- name: TakeInviteFor :one
DELETE FROM links WHERE user_id IS NULL AND lower(email) = lower($1) AND expires_at > $2 RETURNING *;

-- name: DeleteInvite :one
DELETE FROM links WHERE id = $1 AND user_id IS NULL RETURNING email;

-- name: DeleteLinksFor :exec
DELETE FROM links WHERE lower(email) = lower($1) OR user_id = sqlc.narg(user_id);

-- name: DeleteSessions :exec
DELETE FROM sessions;

-- name: DeleteLinks :exec
DELETE FROM links;

-- name: DeleteEveryContactReset :exec
DELETE FROM contact_resets;

-- name: ForgetContactLinks :exec
UPDATE contacts SET link_hash = NULL, link_expires_at = NULL WHERE link_hash IS NOT NULL;

-- name: LinkWorks :one
SELECT (EXISTS (SELECT 1 FROM links WHERE token_hash = $1 AND links.expires_at > $2)
    OR EXISTS (SELECT 1 FROM contacts WHERE link_hash = $1 AND link_expires_at > $2)
    OR EXISTS (SELECT 1 FROM contact_resets r WHERE r.link_hash = $1 AND r.expires_at > $2))::boolean AS works;

-- Clients

-- name: ListClients :many
SELECT * FROM clients
WHERE sqlc.narg(ids)::bigint[] IS NULL OR id = ANY(sqlc.narg(ids)::bigint[])
ORDER BY active DESC, lower(name);

-- name: GetClient :one
SELECT * FROM clients WHERE id = $1;

-- name: CreateClient :one
INSERT INTO clients (name, contact_name, contact_email, address, reference, payment_days, invoice_email, combine_invoices)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id;

-- Others can still add rows that belong to the client.
-- name: LockClient :one
SELECT * FROM clients WHERE id = $1 FOR NO KEY UPDATE;

-- name: UpdateClient :exec
UPDATE clients SET name = $2, contact_name = $3, contact_email = $4, address = $5, active = $6, reference = $7,
    payment_days = $8, invoice_email = $9, reminders_paused = $10, combine_invoices = $11, alerts_paused = $12
WHERE id = $1;

-- name: SetClientRemindersFrom :exec
UPDATE clients SET reminders_from = $2 WHERE id = $1;

-- Agreements

-- name: ListAgreements :many
SELECT sqlc.embed(a), c.name AS client_name
FROM agreements a JOIN clients c ON c.id = a.client_id
WHERE (sqlc.narg(client_ids)::bigint[] IS NULL OR a.client_id = ANY(sqlc.narg(client_ids)::bigint[]))
  AND (sqlc.narg(ids)::bigint[] IS NULL OR a.id = ANY(sqlc.narg(ids)::bigint[]))
ORDER BY lower(c.name), a.start_date, a.id;

-- name: GetAgreement :one
SELECT sqlc.embed(a), c.name AS client_name
FROM agreements a JOIN clients c ON c.id = a.client_id
WHERE a.id = $1;

-- name: LockAgreement :one
SELECT id FROM agreements WHERE id = $1 FOR UPDATE;

-- name: LockAgreementsOfWeek :many
SELECT id FROM agreements WHERE id IN (SELECT t.agreement_id FROM time_entries t
    WHERE t.user_id = sqlc.arg(user_id) AND t.worked_on BETWEEN sqlc.arg(first_day) AND sqlc.arg(last_day))
ORDER BY id FOR UPDATE;

-- name: CreateAgreement :one
INSERT INTO agreements (client_id, name, kind, start_date, end_date, window_months, bill_overage,
    carry_unused, carry_cap_minutes, fixed_fee_pence, estimate_minutes, replaces_id, replaced_end, invoiced_from)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id;

-- name: SetInvoicedFrom :exec
UPDATE agreements SET invoiced_from = $2 WHERE id = $1;

-- name: SetAgreementEnd :exec
UPDATE agreements SET end_date = $2 WHERE id = $1;

-- name: ListTerms :many
SELECT * FROM agreement_terms WHERE agreement_id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY agreement_id, from_date;

-- name: PutTerms :exec
INSERT INTO agreement_terms (agreement_id, from_date, monthly_fee_pence, allowance_minutes, overage_rate_pence)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (agreement_id, from_date) DO UPDATE SET monthly_fee_pence = excluded.monthly_fee_pence,
    allowance_minutes = excluded.allowance_minutes, overage_rate_pence = excluded.overage_rate_pence;

-- name: ListOverrides :many
SELECT * FROM allowance_overrides WHERE agreement_id = ANY(sqlc.arg(ids)::bigint[]);

-- name: PutOverride :exec
INSERT INTO allowance_overrides (agreement_id, month, minutes) VALUES ($1, $2, $3)
ON CONFLICT (agreement_id, month) DO UPDATE SET minutes = excluded.minutes;

-- name: DeleteOverride :exec
DELETE FROM allowance_overrides WHERE agreement_id = $1 AND month = $2;

-- name: UsedByMonth :many
SELECT agreement_id::bigint AS agreement_id, counts_in, sum(minutes)::bigint AS minutes
FROM time_entries WHERE agreement_id = ANY(sqlc.arg(ids)::bigint[]) GROUP BY agreement_id, counts_in;

-- name: LastWorkedOn :one
SELECT max(worked_on)::date AS worked_on FROM time_entries WHERE agreement_id = $1 HAVING count(*) > 0;

-- Projects

-- name: ListProjects :many
SELECT p.*, coalesce(c.name, '') AS client_name, coalesce(a.name, '') AS agreement_name,
    coalesce((SELECT array_agg(m.user_id ORDER BY m.user_id) FROM project_members m WHERE m.project_id = p.id), '{}')::bigint[] AS member_ids
FROM projects p
LEFT JOIN clients c ON c.id = p.client_id
LEFT JOIN agreements a ON a.id = p.agreement_id
WHERE (sqlc.narg(member_id)::bigint IS NULL
   OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.user_id = sqlc.narg(member_id)))
  AND (sqlc.narg(client_id)::bigint IS NULL OR p.client_id = sqlc.narg(client_id))
ORDER BY p.active DESC, lower(coalesce(c.name, '')), lower(p.name), p.id;

-- name: GetProject :one
SELECT * FROM projects WHERE id = $1;

-- name: CreateProject :one
INSERT INTO projects (name, client_id, agreement_id) VALUES ($1, $2, $3) RETURNING id;

-- name: UpdateProject :exec
UPDATE projects SET name = $2, client_id = $3, agreement_id = $4, active = $5 WHERE id = $1;

-- name: RemoveProjectMembers :exec
DELETE FROM project_members WHERE project_id = $1 AND user_id <> ALL(sqlc.arg(keep)::bigint[]);

-- name: AddProjectMembers :exec
INSERT INTO project_members (project_id, user_id, added_on)
SELECT sqlc.arg(project_id), id, sqlc.arg(added_on) FROM users WHERE id = ANY(sqlc.arg(user_ids)::bigint[])
ON CONFLICT DO NOTHING;

-- name: IsProjectMember :one
SELECT EXISTS (SELECT 1 FROM project_members WHERE project_id = $1 AND user_id = $2);

-- Time

-- name: ListTime :many
SELECT t.*, u.name AS user_name, p.name AS project_name, coalesce(c.name, '') AS client_name, p.client_id,
    coalesce(a.name, '') AS agreement_name,
    EXISTS (SELECT 1 FROM periods x WHERE x.agreement_id = t.agreement_id AND x.month = t.counts_in) AS locked
FROM time_entries t
JOIN users u ON u.id = t.user_id
JOIN projects p ON p.id = t.project_id
LEFT JOIN clients c ON c.id = p.client_id
LEFT JOIN agreements a ON a.id = t.agreement_id
WHERE t.worked_on BETWEEN sqlc.arg(from_date) AND sqlc.arg(to_date)
  AND (sqlc.narg(user_id)::bigint IS NULL OR t.user_id = sqlc.narg(user_id))
  AND (sqlc.narg(project_id)::bigint IS NULL OR t.project_id = sqlc.narg(project_id))
  AND (sqlc.narg(client_id)::bigint IS NULL OR p.client_id = sqlc.narg(client_id))
  AND (sqlc.narg(agreement_id)::bigint IS NULL OR t.agreement_id = sqlc.narg(agreement_id))
  AND (sqlc.narg(team_id)::bigint IS NULL
   OR EXISTS (SELECT 1 FROM client_teams ct WHERE ct.client_id = p.client_id AND ct.team_id = sqlc.narg(team_id)))
  AND (sqlc.narg(billable)::boolean IS NULL OR (t.agreement_id IS NOT NULL) = sqlc.narg(billable))
ORDER BY t.worked_on DESC, t.id DESC;

-- name: ListTimeForMonths :many
SELECT t.*, u.name AS user_name, p.name AS project_name
FROM time_entries t
JOIN users u ON u.id = t.user_id
JOIN projects p ON p.id = t.project_id
WHERE t.agreement_id = sqlc.arg(agreement_id) AND t.counts_in BETWEEN sqlc.arg(first_month)::date AND sqlc.arg(last_month)::date
ORDER BY t.worked_on, t.id;

-- Lock its owner first, then its agreement. An agreement that ends can move the
-- month it counts in.
-- name: GetTime :one
SELECT * FROM time_entries WHERE id = $1;

-- name: CreateTime :one
INSERT INTO time_entries (user_id, project_id, agreement_id, worked_on, counts_in, minutes, description)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: UpdateTime :exec
UPDATE time_entries SET project_id = $2, agreement_id = $3, worked_on = $4, counts_in = $5, minutes = $6,
    description = $7,
    billed_before = billed_before AND project_id = $2 AND agreement_id IS NOT DISTINCT FROM $3 AND worked_on = $4
WHERE id = $1;

-- Time that was imported as already billed counts in months before the first
-- that is invoiced here, and in no others. None of them may be closed. Projects
-- that have moved on to a later agreement still have this one for its days.
-- name: PlaceBilledTime :one
WITH RECURSIVE later AS (
    SELECT sqlc.arg(id)::bigint AS id
    UNION ALL
    SELECT a.id FROM agreements a JOIN later l ON a.replaces_id = l.id
), changed AS (
    UPDATE time_entries t SET agreement_id = CASE WHEN t.agreement_id IS NULL THEN sqlc.arg(id)::bigint END,
        counts_in = date_trunc('month', t.worked_on)::date
    WHERE t.billed_before AND CASE WHEN t.worked_on < sqlc.arg(invoiced_from)::date
        THEN t.agreement_id IS NULL AND t.worked_on BETWEEN sqlc.arg(first_day)::date AND coalesce(sqlc.narg(last_day)::date, 'infinity')
            AND t.project_id IN (SELECT p.id FROM projects p JOIN later l ON p.agreement_id = l.id)
        ELSE t.agreement_id = sqlc.arg(id)::bigint END
    RETURNING t.minutes, t.agreement_id
)
SELECT coalesce(sum(minutes) FILTER (WHERE agreement_id IS NOT NULL), 0)::bigint AS added,
    coalesce(sum(minutes) FILTER (WHERE agreement_id IS NULL), 0)::bigint AS removed
FROM changed;

-- name: DeleteTime :exec
DELETE FROM time_entries WHERE id = $1;

-- Month end

-- name: LastClosedMonths :many
SELECT agreement_id, max(month)::date AS month FROM periods
WHERE agreement_id = ANY(sqlc.arg(ids)::bigint[]) GROUP BY agreement_id;

-- name: CreatePeriod :exec
INSERT INTO periods (agreement_id, month, fee_pence, allowed_minutes, used_minutes, balance_minutes, closed_by)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: DeletePeriodsFrom :exec
DELETE FROM periods WHERE agreement_id = $1 AND month >= $2;

-- name: KeepWaiver :exec
INSERT INTO past_waivers (agreement_id, month, minutes, reason)
SELECT s.agreement_id, s.month, s.waived_minutes, s.waived_reason FROM settlements s WHERE s.agreement_id = $1 AND s.month = $2 AND s.waived_minutes > 0
ON CONFLICT (agreement_id, month) DO UPDATE SET minutes = excluded.minutes, reason = excluded.reason;

-- name: GetPastWaiver :one
SELECT * FROM past_waivers WHERE agreement_id = $1 AND month = $2;

-- name: ForgetWaiver :exec
DELETE FROM past_waivers WHERE agreement_id = $1 AND month = $2;

-- name: CreateSettlement :exec
INSERT INTO settlements (agreement_id, month, first_month, balance_minutes, billed_minutes, waived_minutes,
    waived_reason, rate_pence, amount_pence, absorbed_minutes, expired_minutes, carried_out_minutes)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: ListSettlements :many
SELECT * FROM settlements WHERE agreement_id = $1 ORDER BY month;

-- Invoices

-- name: CreateInvoice :one
INSERT INTO invoices (client_id, seller_name, seller_address, payment_details, buyer_name, buyer_contact,
    buyer_address, tax_label, tax_rate_bp, seller_company_number, seller_tax_number, buyer_reference, note,
    in_portal, joins)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING id;

-- Months and names go together. A fixed price has no month, which is the year 1.
-- name: ListInvoices :many
SELECT i.id, i.status, i.number, i.issued_on, i.due_on, i.paid_on, i.tax_rate_bp, i.tax_label,
    i.buyer_name, i.buyer_reference, i.client_id, i.in_portal,
    ARRAY(SELECT p.name FROM invoice_parts p WHERE p.invoice_id = i.id ORDER BY p.position, p.id)::text[] AS names,
    ARRAY(SELECT coalesce(p.month, '0001-01-01') FROM invoice_parts p WHERE p.invoice_id = i.id ORDER BY p.position, p.id)::date[] AS months,
    coalesce((SELECT sum(l.amount_pence) FROM invoice_lines l WHERE l.invoice_id = i.id), 0)::bigint AS subtotal_pence
FROM invoices i
WHERE sqlc.narg(client)::bigint IS NULL OR i.client_id = sqlc.narg(client)
ORDER BY i.number DESC NULLS FIRST, i.id DESC;

-- name: GetInvoice :one
SELECT * FROM invoices WHERE id = $1;

-- name: LockInvoice :one
SELECT * FROM invoices WHERE id = $1 FOR UPDATE;

-- name: IssueInvoice :exec
UPDATE invoices SET status = 'issued', number = $2, issued_on = $3, due_on = $4, seller_name = $5,
    seller_address = $6, payment_details = $7, buyer_name = $8, buyer_contact = $9, buyer_address = $10,
    tax_label = $11, tax_rate_bp = $12, seller_company_number = $13, seller_tax_number = $14, buyer_reference = $15
WHERE id = $1;

-- name: SetInvoiceStatus :exec
UPDATE invoices SET status = $2, paid_on = $3, voided_on = $4 WHERE id = $1;

-- name: DeleteInvoice :exec
DELETE FROM invoices WHERE id = $1;

-- What is on an invoice

-- What came from the agreements is first, then what was added, then discounts.
-- name: ListInvoiceLines :many
SELECT l.* FROM invoice_lines l LEFT JOIN invoice_parts p ON p.id = l.part_id
WHERE l.invoice_id = $1
ORDER BY CASE l.kind WHEN 'charge' THEN 0 WHEN 'added' THEN 1 ELSE 2 END, p.position, p.id, l.position, l.id;

-- name: CreateInvoiceLine :exec
INSERT INTO invoice_lines (invoice_id, part_id, position, kind, description, amount_pence, percent_bp, discount_pence)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: SetLineAmount :exec
UPDATE invoice_lines SET amount_pence = $2 WHERE id = $1;

-- Makes a discount the amount that it came to.
-- name: FixDiscount :exec
UPDATE invoice_lines SET percent_bp = NULL, discount_pence = -amount_pence, description = $2 WHERE id = $1;

-- name: MoveAddedLines :exec
UPDATE invoice_lines SET invoice_id = sqlc.arg(into_invoice), position = position + sqlc.arg(after)::integer
WHERE invoice_id = sqlc.arg(from_invoice) AND kind <> 'charge';

-- name: DeleteAddedLines :exec
DELETE FROM invoice_lines WHERE invoice_id = $1 AND kind <> 'charge';

-- name: DeletePartLines :exec
DELETE FROM invoice_lines WHERE part_id = $1;

-- name: ListParts :many
SELECT * FROM invoice_parts WHERE invoice_id = $1 ORDER BY position, id;

-- name: ListPartsOf :many
SELECT * FROM invoice_parts WHERE invoice_id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY position, id;

-- name: ListLinesOf :many
SELECT * FROM invoice_lines WHERE invoice_id = ANY(sqlc.arg(ids)::bigint[]);

-- The one invoice that a month or a fixed price is on, unless that is void.
-- name: GetLivePart :one
SELECT p.id AS part_id, p.drafted_at, i.id, i.status, i.number
FROM invoice_parts p JOIN invoices i ON i.id = p.invoice_id
WHERE p.agreement_id = $1 AND p.month IS NOT DISTINCT FROM sqlc.narg(month)::date AND p.live AND NOT p.top_up;

-- name: CreatePart :one
INSERT INTO invoice_parts (invoice_id, position, agreement_id, name, month, statement, top_up, drafted_at)
SELECT sqlc.arg(invoice_id), coalesce(max(p.position) + 1, 0), sqlc.arg(agreement_id), sqlc.arg(name), sqlc.narg(month),
    sqlc.narg(statement), sqlc.arg(top_up), coalesce(sqlc.narg(drafted_at)::timestamptz, now())
FROM invoice_parts p WHERE p.invoice_id = sqlc.arg(invoice_id)
RETURNING id;

-- name: FillPart :exec
UPDATE invoice_parts SET statement = $2, drafted_at = now() WHERE id = $1;

-- Keeps its place on a draft while the month is open.
-- name: EmptyPart :exec
UPDATE invoice_parts SET statement = NULL, drafted_at = NULL WHERE id = $1;

-- Its lines go with it.
-- name: MovePart :exec
UPDATE invoice_parts SET invoice_id = $2, position = $3 WHERE id = $1;

-- name: DeletePart :exec
DELETE FROM invoice_parts WHERE id = $1;

-- name: ReleaseParts :exec
UPDATE invoice_parts SET live = false WHERE invoice_id = $1;

-- What is on a void invoice and could be drafted again: a month that is still
-- closed as it was then, or a fixed price, and on no other invoice since. Parts
-- are numbered in the order they were drafted. Invoices are not a guide to that,
-- as a part can move to an older one.
-- name: ListFreeParts :many
SELECT p.* FROM invoice_parts p
WHERE p.invoice_id = $1 AND NOT p.live AND p.drafted_at IS NOT NULL AND NOT p.top_up
  AND (p.month IS NULL OR EXISTS (SELECT 1 FROM periods x
      WHERE x.agreement_id = p.agreement_id AND x.month = p.month AND x.closed_at = p.drafted_at))
  AND NOT EXISTS (SELECT 1 FROM invoice_parts o
      WHERE o.agreement_id = p.agreement_id AND o.month IS NOT DISTINCT FROM p.month AND (o.live OR o.id > p.id))
ORDER BY p.position, p.id;

-- The void invoice that a closed month was last on.
-- name: GetVoidInvoice :one
SELECT i.id, i.status, i.number FROM invoice_parts p
JOIN invoices i ON i.id = p.invoice_id
JOIN periods x ON x.agreement_id = p.agreement_id AND x.month = p.month AND x.closed_at = p.drafted_at
WHERE p.agreement_id = $1 AND p.month = sqlc.arg(month)::date AND i.status = 'void'
ORDER BY p.id DESC LIMIT 1;

-- Every month and fixed price that is on a void invoice and no other, unless
-- it was opened again since.
-- name: ListUninvoiced :many
SELECT DISTINCT ON (p.agreement_id, p.month) p.agreement_id, c.name AS client_name, p.name, p.month, i.id, i.status, i.number
FROM invoice_parts p JOIN invoices i ON i.id = p.invoice_id JOIN clients c ON c.id = i.client_id
WHERE i.status = 'void' AND i.voided_on > sqlc.arg(after)::date AND p.drafted_at IS NOT NULL AND NOT p.top_up
  AND (p.month IS NULL OR EXISTS (SELECT 1 FROM periods x
      WHERE x.agreement_id = p.agreement_id AND x.month = p.month AND x.closed_at = p.drafted_at))
  AND NOT EXISTS (SELECT 1 FROM invoice_parts o
      WHERE o.agreement_id = p.agreement_id AND o.month IS NOT DISTINCT FROM p.month AND o.live)
ORDER BY p.agreement_id, p.month, p.id DESC;

-- Whether a month or a fixed price was last on an invoice that was hidden.
-- name: WasHidden :one
SELECT coalesce((SELECT NOT i.in_portal FROM invoice_parts p JOIN invoices i ON i.id = p.invoice_id
    WHERE p.agreement_id = $1 AND p.month IS NOT DISTINCT FROM sqlc.narg(month)::date AND i.status = 'void' AND NOT p.top_up
    ORDER BY p.id DESC LIMIT 1), false)::boolean;

-- A client's other drafts, or all of them.
-- name: ListDrafts :many
SELECT * FROM invoices WHERE client_id = $1 AND status = 'draft' AND id <> sqlc.arg(leave_out)::bigint ORDER BY id;

-- The drafts that new charges could join, oldest first.
-- name: ListJoinable :many
SELECT id FROM invoices WHERE client_id = $1 AND status = 'draft' AND joins AND in_portal ORDER BY id;

-- name: ChangeDraft :exec
UPDATE invoices SET note = $2, in_portal = $3, joins = $4, revision = revision + 1 WHERE id = $1;

-- Whoever issues a draft has to have seen how they are set.
-- name: SetInvoiceOptions :exec
UPDATE invoices SET in_portal = $2, joins = $3, revision = revision + (status = 'draft')::integer WHERE id = $1;

-- name: DeleteAgreement :exec
DELETE FROM agreements WHERE id = $1;

-- Teams

-- name: ListTeams :many
SELECT * FROM teams ORDER BY kind, lower(name);

-- name: GetTeam :one
SELECT * FROM teams WHERE id = $1;

-- name: CreateTeam :one
INSERT INTO teams (name, kind, sees_money) VALUES ($1, $2, $3) RETURNING id;

-- name: UpdateTeam :execrows
UPDATE teams SET name = $2, kind = $3, sees_money = $4 WHERE id = $1;

-- name: DeleteTeam :execrows
DELETE FROM teams WHERE id = $1;

-- name: ListTeamMembers :many
SELECT m.team_id, m.user_id, m.lead, u.name, u.email, u.active
FROM team_members m JOIN users u ON u.id = m.user_id
ORDER BY m.team_id, m.lead DESC, lower(u.name), u.id;

-- name: ListMemberships :many
SELECT m.team_id, m.lead, t.name, t.kind, t.sees_money
FROM team_members m JOIN teams t ON t.id = m.team_id
WHERE m.user_id = $1 ORDER BY t.kind, lower(t.name);

-- name: PutTeamMember :exec
INSERT INTO team_members (team_id, user_id, lead) VALUES ($1, $2, $3)
ON CONFLICT (team_id, user_id) DO UPDATE SET lead = excluded.lead;

-- name: AddTeamMember :exec
INSERT INTO team_members (team_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveTeamMembersExcept :exec
DELETE FROM team_members WHERE team_id = $1 AND user_id <> ALL(sqlc.arg(keep)::bigint[]);

-- name: ListClientTeams :many
SELECT ct.client_id, ct.team_id, ct.owner_id, t.name AS team_name, t.kind, t.sees_money,
    coalesce(u.name, '') AS owner_name
FROM client_teams ct
JOIN teams t ON t.id = ct.team_id
LEFT JOIN users u ON u.id = ct.owner_id
ORDER BY ct.client_id, t.kind, lower(t.name);

-- name: PutClientTeam :exec
INSERT INTO client_teams (client_id, team_id, owner_id) VALUES ($1, $2, $3)
ON CONFLICT (client_id, team_id) DO UPDATE SET owner_id = excluded.owner_id;

-- name: SetClientOwner :execrows
UPDATE client_teams SET owner_id = $3 WHERE client_id = $1 AND team_id = $2;

-- name: DeleteClientTeam :execrows
DELETE FROM client_teams WHERE client_id = $1 AND team_id = $2;

-- name: HoursByClientMonth :many
SELECT p.client_id::bigint AS client_id, date_trunc('month', t.worked_on)::date AS month, sum(t.minutes)::bigint AS minutes
FROM time_entries t JOIN projects p ON p.id = t.project_id
WHERE p.client_id = ANY(sqlc.arg(client_ids)::bigint[]) AND t.worked_on >= sqlc.arg(since)
GROUP BY 1, 2;

-- name: LastWorkByClient :many
SELECT p.client_id::bigint AS client_id, max(t.worked_on)::date AS worked_on
FROM time_entries t JOIN projects p ON p.id = t.project_id
WHERE p.client_id = ANY(sqlc.arg(client_ids)::bigint[])
GROUP BY 1;

-- name: BilledByClientMonth :many
SELECT i.client_id, date_trunc('month', i.issued_on)::date AS month, sum(l.amount_pence)::bigint AS pence
FROM invoices i JOIN invoice_lines l ON l.invoice_id = i.id
WHERE i.client_id = ANY(sqlc.arg(client_ids)::bigint[]) AND i.status IN ('issued', 'paid') AND i.issued_on >= sqlc.arg(since)::date
GROUP BY 1, 2;

-- name: RecentWork :many
SELECT t.id, t.worked_on, t.minutes, t.description, u.name AS user_name, p.name AS project_name
FROM time_entries t
JOIN users u ON u.id = t.user_id
JOIN projects p ON p.id = t.project_id
WHERE p.client_id = $1
ORDER BY t.worked_on DESC, t.id DESC LIMIT 8;

-- Sign-in

-- name: GetAuth :one
SELECT * FROM auth_settings;

-- name: LockAuth :one
SELECT * FROM auth_settings FOR UPDATE;

-- name: UpdateAuth :exec
UPDATE auth_settings SET password_on = $1, passkeys_on = $2, codes = $3, sso_domains = $4, sso_create = $5,
    oidc_on = $6, oidc_name = $7, oidc_issuer = $8, oidc_client_id = $9, oidc_secret = $10,
    saml_on = $11, saml_name = $12, saml_metadata = $13, scim_on = $14;

-- name: SetSCIMToken :exec
UPDATE auth_settings SET scim_token = $1, scim_token_at = $2;

-- name: CreatePasskey :exec
INSERT INTO passkeys (user_id, name, credential_id, credential, created_at) VALUES ($1, $2, $3, $4, $5);

-- name: ListPasskeys :many
SELECT * FROM passkeys WHERE user_id = $1 ORDER BY created_at, id;

-- name: UsePasskey :exec
UPDATE passkeys SET credential = $2, last_used_at = $3 WHERE credential_id = $1;

-- name: DeletePasskey :execrows
DELETE FROM passkeys WHERE id = $1 AND user_id = $2;

-- name: DeletePasskeysOf :exec
DELETE FROM passkeys WHERE user_id = $1;

-- name: GetAuthenticator :one
SELECT * FROM authenticators WHERE user_id = $1;

-- name: LockAuthenticator :one
SELECT * FROM authenticators WHERE user_id = $1 FOR UPDATE;

-- name: PutAuthenticator :exec
INSERT INTO authenticators (user_id, secret) VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET secret = excluded.secret, last_step = 0 WHERE NOT authenticators.confirmed;

-- name: AcceptCode :exec
UPDATE authenticators SET confirmed = true, last_step = $2, failures = 0, locked_until = NULL WHERE user_id = $1;

-- name: RejectCode :exec
UPDATE authenticators SET failures = $2, locked_until = $3 WHERE user_id = $1;

-- name: DeleteAuthenticator :exec
DELETE FROM authenticators WHERE user_id = $1;

-- name: AddRecoveryCodes :exec
INSERT INTO recovery_codes (user_id, code_hash) SELECT sqlc.arg(user_id), unnest(sqlc.arg(hashes)::bytea[]);

-- name: UseRecoveryCode :execrows
DELETE FROM recovery_codes WHERE user_id = $1 AND code_hash = $2;

-- name: CountRecoveryCodes :one
SELECT count(*) FROM recovery_codes WHERE user_id = $1;

-- name: DeleteRecoveryCodes :exec
DELETE FROM recovery_codes WHERE user_id = $1;

-- name: ListProtection :many
SELECT u.id, (u.password_hash IS NOT NULL)::boolean AS has_password,
    (SELECT count(*) FROM passkeys p WHERE p.user_id = u.id) AS passkeys,
    EXISTS (SELECT 1 FROM authenticators a WHERE a.user_id = u.id AND a.confirmed) AS codes,
    EXISTS (SELECT 1 FROM identities i WHERE i.user_id = u.id) AS sso,
    (u.scim_id IS NOT NULL)::boolean AS scim
FROM users u;

-- name: GetIdentity :one
SELECT user_id FROM identities WHERE provider = $1 AND issuer = $2 AND subject = $3;

-- name: CreateIdentity :exec
INSERT INTO identities (provider, issuer, subject, user_id) VALUES ($1, $2, $3, $4);

-- name: CreateSAMLRequest :exec
INSERT INTO saml_requests (relay_hash, request_id, expires_at) VALUES ($1, $2, $3);

-- name: GetSAMLRequest :one
SELECT * FROM saml_requests WHERE relay_hash = $1 AND expires_at > $2 AND answer IS NULL;

-- name: AnswerSAMLRequest :execrows
UPDATE saml_requests SET answer = $2 WHERE relay_hash = $1 AND answer IS NULL;

-- name: TakeSAMLAnswer :one
DELETE FROM saml_requests WHERE relay_hash = $1 AND expires_at > $2 AND answer IS NOT NULL RETURNING answer;

-- name: DeleteOldSAMLRequests :exec
DELETE FROM saml_requests WHERE expires_at <= $1;

-- SCIM

-- name: ListSCIMUsers :many
SELECT * FROM users
WHERE NOT scim_deleted
  AND (sqlc.narg(email)::text IS NULL OR lower(email) = lower(sqlc.narg(email)))
  AND (sqlc.narg(scim_id)::text IS NULL OR scim_id = sqlc.narg(scim_id))
ORDER BY id;

-- name: UpdateSCIMUser :exec
UPDATE users SET email = $2, name = $3, scim_id = $4, active = $5, scim_deleted = $6,
    session_version = session_version + CASE WHEN active AND NOT $5 THEN 1 ELSE 0 END
WHERE id = $1;

-- name: ResetAccess :exec
UPDATE users SET role = 'member', password_hash = NULL, session_version = session_version + 1 WHERE id = $1;

-- name: DeleteIdentitiesOf :exec
DELETE FROM identities WHERE user_id = $1;

-- name: LeaveTeams :exec
DELETE FROM team_members WHERE user_id = $1;

-- name: LeaveProjects :exec
DELETE FROM project_members WHERE user_id = $1;

-- name: ListSCIMGroups :many
SELECT g.*, coalesce((SELECT array_agg(m.user_id ORDER BY m.user_id) FROM scim_group_members m WHERE m.group_id = g.id), '{}')::bigint[] AS member_ids
FROM scim_groups g
WHERE (sqlc.narg(id)::bigint IS NULL OR g.id = sqlc.narg(id))
  AND (sqlc.narg(name)::text IS NULL OR lower(g.name) = lower(sqlc.narg(name)))
ORDER BY lower(g.name);

-- name: CreateSCIMGroup :one
INSERT INTO scim_groups (name, external_id) VALUES ($1, $2) RETURNING id;

-- name: UpdateSCIMGroup :exec
UPDATE scim_groups SET name = $2, external_id = $3 WHERE id = $1;

-- name: LinkSCIMGroup :execrows
UPDATE scim_groups SET team_id = $2 WHERE id = $1;

-- name: DeleteSCIMGroup :execrows
DELETE FROM scim_groups WHERE id = $1;

-- name: ClearSCIMGroupMembers :exec
DELETE FROM scim_group_members WHERE group_id = $1;

-- name: AddSCIMGroupMembers :exec
INSERT INTO scim_group_members (group_id, user_id)
SELECT sqlc.arg(group_id), id FROM users WHERE id = ANY(sqlc.arg(user_ids)::bigint[]) AND NOT scim_deleted;

-- name: SyncTeamRemovals :exec
DELETE FROM team_members t
WHERE t.team_id = $1 AND NOT EXISTS (
    SELECT 1 FROM scim_groups g JOIN scim_group_members m ON m.group_id = g.id
    WHERE g.team_id = t.team_id AND m.user_id = t.user_id);

-- name: SyncTeamAdditions :exec
INSERT INTO team_members (team_id, user_id)
SELECT DISTINCT g.team_id, m.user_id FROM scim_groups g JOIN scim_group_members m ON m.group_id = g.id
WHERE g.team_id = sqlc.arg(team_id)::bigint
ON CONFLICT DO NOTHING;

-- name: ListLinkedTeams :many
SELECT DISTINCT team_id::bigint AS team_id FROM scim_groups WHERE team_id IS NOT NULL;

-- Activity

-- name: AddEvent :exec
INSERT INTO events (at, actor_id, actor, area, summary) VALUES ($1, $2, $3, $4, $5);

-- name: ListEvents :many
SELECT * FROM events
WHERE (sqlc.narg(before)::bigint IS NULL OR id < sqlc.narg(before))
  AND (sqlc.narg(area)::text IS NULL OR area = sqlc.narg(area))
ORDER BY id DESC LIMIT sqlc.arg(most);

-- Client portal

-- name: GetLogo :one
SELECT type, image, version FROM logo;

-- name: LogoVersion :one
SELECT coalesce((SELECT version FROM logo), '')::text AS version;

-- name: PutLogo :exec
INSERT INTO logo (type, image, version) VALUES ($1, $2, $3)
ON CONFLICT (only_row) DO UPDATE SET type = excluded.type, image = excluded.image, version = excluded.version;

-- name: DeleteLogo :execrows
DELETE FROM logo;

-- name: GetPortalSettings :one
SELECT * FROM portal_settings;

-- name: LockPortalSettings :one
SELECT * FROM portal_settings FOR UPDATE;

-- name: UpdatePortalSettings :exec
UPDATE portal_settings SET enabled = $1, colour = $2, welcome = $3, view = $4;

-- name: ListClientPortals :many
SELECT * FROM client_portals;

-- name: GetClientPortal :one
SELECT * FROM client_portals WHERE client_id = $1;

-- name: PutClientPortal :exec
INSERT INTO client_portals (client_id, enabled, view) VALUES ($1, $2, $3)
ON CONFLICT (client_id) DO UPDATE SET enabled = excluded.enabled, view = excluded.view;

-- name: ListPortalClients :many
SELECT c.id, c.name, coalesce(p.enabled, false)::boolean AS enabled, (p.view IS NOT NULL)::boolean AS custom,
    (SELECT count(*) FROM contacts x WHERE x.client_id = c.id) AS contacts
FROM clients c LEFT JOIN client_portals p ON p.client_id = c.id
WHERE c.active ORDER BY lower(c.name);

-- name: ListContacts :many
SELECT sqlc.embed(c), coalesce(e.status, '') AS email_status, coalesce(e.problem, '') AS email_problem
FROM contacts c LEFT JOIN emails e ON e.link_hash = c.link_hash
WHERE c.client_id = $1 ORDER BY lower(c.name), c.id;

-- name: GetContact :one
SELECT * FROM contacts WHERE id = $1;

-- name: GetContactByEmail :one
SELECT * FROM contacts WHERE lower(email) = lower($1);

-- name: CreateContact :one
INSERT INTO contacts (client_id, name, email, link_hash, link_expires_at) VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- name: SetContactLink :exec
UPDATE contacts SET link_hash = $2, link_expires_at = $3 WHERE id = $1;

-- name: GetContactByLink :one
SELECT * FROM contacts
WHERE (link_hash = sqlc.arg(link_hash)::bytea AND link_expires_at > sqlc.arg(now)::timestamptz)
   OR id IN (SELECT r.contact_id FROM contact_resets r WHERE r.link_hash = sqlc.arg(link_hash)::bytea AND r.expires_at > sqlc.arg(now)::timestamptz);

-- name: AddContactReset :exec
INSERT INTO contact_resets (link_hash, contact_id, expires_at) VALUES ($1, $2, $3);

-- name: TakeContactReset :one
DELETE FROM contact_resets WHERE link_hash = $1 AND expires_at > $2 RETURNING contact_id;

-- name: DeleteContactResets :exec
DELETE FROM contact_resets WHERE contact_id = $1;

-- name: DeleteOldContactResets :exec
DELETE FROM contact_resets WHERE expires_at < $1;

-- name: TakeContactLink :one
UPDATE contacts SET link_hash = NULL, link_expires_at = NULL WHERE link_hash = $1 AND link_expires_at > $2 RETURNING id;

-- name: SetContactPassword :one
UPDATE contacts SET password_hash = $2, name = $3, session_version = session_version + 1, link_hash = NULL, link_expires_at = NULL
WHERE id = $1 RETURNING *;

-- name: ContactSignedIn :exec
UPDATE contacts SET last_sign_in_at = $2 WHERE id = $1;

-- name: DeleteContact :exec
DELETE FROM contacts WHERE id = $1;

-- What a client may see of its time. Work under an agreement is settled once
-- its month is closed, and any other work once the month is over.

-- Months that were invoiced elsewhere are as good as closed.
-- name: PortalTime :many
SELECT t.id, t.worked_on, t.minutes, t.description, t.agreement_id, u.name AS user_name, p.name AS project_name
FROM time_entries t
JOIN users u ON u.id = t.user_id
JOIN projects p ON p.id = t.project_id
LEFT JOIN agreements a ON a.id = t.agreement_id
WHERE p.client_id = sqlc.arg(client_id) AND t.counts_in = sqlc.arg(month)
  AND (sqlc.arg(unbilled)::boolean OR t.agreement_id IS NOT NULL)
  AND (sqlc.arg(open_months)::boolean OR CASE WHEN a.kind NOT IN ('fixed', 'prepaid')
      THEN EXISTS (SELECT 1 FROM periods x WHERE x.agreement_id = t.agreement_id AND x.month = t.counts_in)
        OR t.counts_in < least(a.invoiced_from, sqlc.arg(this_month)::date) AND a.invoiced_from IS NOT NULL
      ELSE t.counts_in < sqlc.arg(this_month)::date END)
ORDER BY t.worked_on, t.id;

-- name: PortalMonths :many
SELECT t.counts_in AS month, sum(t.minutes)::bigint AS minutes
FROM time_entries t
JOIN projects p ON p.id = t.project_id
LEFT JOIN agreements a ON a.id = t.agreement_id
WHERE p.client_id = sqlc.arg(client_id)
  AND (sqlc.arg(unbilled)::boolean OR t.agreement_id IS NOT NULL)
  AND (sqlc.arg(open_months)::boolean OR CASE WHEN a.kind NOT IN ('fixed', 'prepaid')
      THEN EXISTS (SELECT 1 FROM periods x WHERE x.agreement_id = t.agreement_id AND x.month = t.counts_in)
        OR t.counts_in < least(a.invoiced_from, sqlc.arg(this_month)::date) AND a.invoiced_from IS NOT NULL
      ELSE t.counts_in < sqlc.arg(this_month)::date END)
GROUP BY t.counts_in ORDER BY t.counts_in;

-- Reports

-- name: TimeTotals :one
SELECT coalesce(sum(t.minutes), 0)::bigint AS total,
    coalesce(sum(t.minutes) FILTER (WHERE t.agreement_id IS NOT NULL), 0)::bigint AS billable
FROM time_entries t JOIN projects p ON p.id = t.project_id
WHERE t.worked_on BETWEEN sqlc.arg(from_date) AND sqlc.arg(to_date)
  AND (sqlc.narg(user_id)::bigint IS NULL OR t.user_id = sqlc.narg(user_id))
  AND (sqlc.narg(project_id)::bigint IS NULL OR t.project_id = sqlc.narg(project_id))
  AND (sqlc.narg(client_id)::bigint IS NULL OR p.client_id = sqlc.narg(client_id))
  AND (sqlc.narg(agreement_id)::bigint IS NULL OR t.agreement_id = sqlc.narg(agreement_id))
  AND (sqlc.narg(team_id)::bigint IS NULL
   OR EXISTS (SELECT 1 FROM client_teams ct WHERE ct.client_id = p.client_id AND ct.team_id = sqlc.narg(team_id)))
  AND (sqlc.narg(billable)::boolean IS NULL OR (t.agreement_id IS NOT NULL) = sqlc.narg(billable));

-- name: ListSettlementsOf :many
SELECT * FROM settlements WHERE agreement_id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY agreement_id, month;

-- name: ClientsOfTeam :many
SELECT client_id FROM client_teams WHERE team_id = $1;

-- name: ListSavedReports :many
SELECT r.*, u.name AS owner FROM saved_reports r JOIN users u ON u.id = r.user_id
WHERE r.user_id = $1 OR r.shared ORDER BY lower(r.name), r.id;

-- name: SaveReport :one
INSERT INTO saved_reports (user_id, name, query, shared) VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, lower(name)) DO UPDATE SET name = excluded.name, query = excluded.query, shared = excluded.shared
RETURNING id;

-- name: DeleteSavedReport :execrows
DELETE FROM saved_reports WHERE id = $1 AND (user_id = sqlc.arg(user_id) OR sqlc.arg(any_owner)::boolean);

-- Email

-- name: GetEmailSettings :one
SELECT * FROM email_settings;

-- name: LockEmailSettings :one
SELECT * FROM email_settings FOR UPDATE;

-- Nobody can turn email off before the transaction ends.
-- name: ShareEmailSettings :one
SELECT * FROM email_settings FOR SHARE;

-- name: UpdateEmailSettings :exec
UPDATE email_settings SET enabled = $1, host = $2, port = $3, security = $4, username = $5, password = $6, from_name = $7,
    from_address = $8, reply_to = $9, copy_to = $10, reminders = $11, reminder_days = $12, reminder_note = $13,
    reminders_from = $14, staff_alerts = $15, client_alerts = $16, alert_note = $17, problem = '', retry_at = NULL;

-- Only if the settings are still the ones that were tried. Entering the
-- password again always changes how it is stored.
-- name: SetEmailProblem :exec
UPDATE email_settings SET problem = $1, retry_at = $2
WHERE host = $3 AND port = $4 AND security = $5 AND username = $6 AND password IS NOT DISTINCT FROM $7;

-- The server was started without email, though it is turned on.
-- name: HoldEmail :execrows
UPDATE email_settings SET held = true WHERE enabled AND NOT held;

-- Reminders that fell due meanwhile are left out.
-- name: ReleaseEmail :exec
UPDATE email_settings SET held = false, reminders_from = $1 WHERE held;

-- Sending the same again before it has gone replaces what it says. If it is
-- going out right now, raising "attempts" has it go again with the new words.
-- name: AddEmail :exec
INSERT INTO emails (kind, recipient, is_copy, invoice_id, reminder_day, note, secret, link_hash, next_at, created_at, first_at, alert_id, request_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9, $9, $10, $11)
ON CONFLICT (invoice_id, kind, lower(recipient)) WHERE status = 'waiting' AND invoice_id IS NOT NULL
DO UPDATE SET note = excluded.note, created_at = excluded.created_at, is_copy = emails.is_copy AND excluded.is_copy,
    attempts = emails.attempts + (emails.note <> excluded.note)::integer,
    next_at = CASE WHEN emails.note <> excluded.note THEN excluded.next_at ELSE emails.next_at END;

-- name: CountAsking :one
SELECT count(*) FROM emails WHERE status = 'waiting' AND kind IN ('forgot', 'portal-forgot');

-- The person themselves asked for these, so they are limited.
-- name: LinksAskedFor :one
SELECT count(*) FILTER (WHERE created_at > sqlc.arg(recent)::timestamptz) AS recent, count(*) AS today
FROM emails
WHERE kind = $1 AND lower(recipient) = lower(sqlc.arg(recipient)::text) AND created_at > sqlc.arg(since)::timestamptz;

-- name: ClaimAsking :one
UPDATE emails SET attempts = attempts + 1, next_at = sqlc.arg(until)::timestamptz
WHERE id = (
    SELECT e.id FROM emails e WHERE e.status = 'waiting' AND e.next_at <= sqlc.arg(now)::timestamptz AND e.kind IN ('forgot', 'portal-forgot')
    ORDER BY e.id LIMIT 1 FOR UPDATE SKIP LOCKED
) RETURNING *;

-- Links come first, as somebody is waiting for those. An abandoned claim ends
-- by itself, in case a server stops while sending.
-- name: ClaimEmail :one
UPDATE emails SET attempts = attempts + 1, next_at = sqlc.arg(until)::timestamptz
WHERE id = (
    SELECT e.id FROM emails e WHERE e.status = 'waiting' AND e.next_at <= sqlc.arg(now)::timestamptz AND e.kind NOT IN ('forgot', 'portal-forgot')
    ORDER BY e.invoice_id IS NOT NULL OR e.week IS NOT NULL, e.next_at, e.id LIMIT 1 FOR UPDATE SKIP LOCKED
) RETURNING *;

-- Whether a message is still the one that was claimed: not cancelled, nor
-- given other words.
-- name: EmailStands :one
SELECT EXISTS (SELECT 1 FROM emails WHERE id = $1 AND attempts = $2 AND status = 'waiting');

-- What was sent was sent, even if it was cancelled meanwhile.
-- name: FinishEmail :exec
UPDATE emails SET status = sqlc.arg(status), problem = $3, sent_at = $4, secret = NULL
WHERE id = $1 AND attempts = $2 AND (status = 'waiting' OR sqlc.arg(status) = 'sent');

-- name: PostponeEmail :exec
UPDATE emails SET next_at = $3, problem = $4 WHERE id = $1 AND attempts = $2 AND status = 'waiting';

-- name: AnswerAsking :exec
UPDATE emails SET kind = $2, recipient = $3, secret = $4, link_hash = $5 WHERE id = $1;

-- name: DeleteEmail :exec
DELETE FROM emails WHERE id = $1;

-- name: ExpireEmails :exec
UPDATE emails SET status = 'failed', secret = NULL, problem = CASE WHEN problem = '' THEN 'It could not be sent within a day.' ELSE problem END
WHERE status = 'waiting' AND created_at < sqlc.arg(before)::timestamptz AND next_at <= sqlc.arg(now)::timestamptz;

-- name: CancelEmails :exec
UPDATE emails SET status = 'cancelled', secret = NULL
WHERE status = 'waiting' AND (sqlc.narg(invoice)::bigint IS NULL OR invoice_id = sqlc.narg(invoice))
  AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind));

-- When email is turned off. Whoever sent something is told that it never went.
-- name: StopEmails :exec
UPDATE emails SET status = CASE WHEN kind IN ('reminder', 'hours', 'hours-client', 'forgot', 'portal-forgot', 'nudge', 'week-returned') THEN 'cancelled' ELSE 'failed' END,
    problem = $1, secret = NULL
WHERE status = 'waiting';

-- name: CancelClientReminders :exec
UPDATE emails SET status = 'cancelled' FROM invoices i
WHERE emails.status = 'waiting' AND emails.kind = 'reminder' AND i.id = emails.invoice_id AND i.client_id = $1;

-- What an invoice was sent is kept with it.
-- name: DeleteOldEmails :exec
DELETE FROM emails WHERE created_at < $1 AND status <> 'waiting' AND invoice_id IS NULL;

-- name: ListEmails :many
SELECT e.*, i.number, i.buyer_name, a.id AS agreement_id, a.name AS agreement_name, c.name AS client_name
FROM emails e
LEFT JOIN invoices i ON i.id = e.invoice_id
LEFT JOIN hour_alerts h ON h.id = e.alert_id
LEFT JOIN agreements a ON a.id = h.agreement_id
LEFT JOIN clients c ON c.id = a.client_id
WHERE e.kind NOT IN ('forgot', 'portal-forgot') AND e.created_at > sqlc.arg(since)::timestamptz
  AND (sqlc.narg(status)::text IS NULL OR e.status = sqlc.narg(status))
  AND (sqlc.narg(before)::bigint IS NULL OR e.id < sqlc.narg(before))
ORDER BY e.id DESC LIMIT sqlc.arg(most);

-- name: CountEmails :one
SELECT count(*) AS everything, count(*) FILTER (WHERE status = 'waiting') AS waiting, count(*) FILTER (WHERE status = 'failed') AS failed
FROM emails WHERE kind NOT IN ('forgot', 'portal-forgot') AND created_at > $1;

-- name: ListInvoiceEmails :many
SELECT * FROM emails WHERE invoice_id = $1 AND status <> 'cancelled' ORDER BY created_at DESC, id DESC;

-- Who else had the same email. All of one sending have the same time.
-- name: ListSentWith :many
SELECT recipient FROM emails WHERE invoice_id = $1 AND kind = $2 AND created_at = $3 AND NOT is_copy ORDER BY id;

-- Invoices still owed whose latest sending did not reach everybody. A reminder
-- does not make up for an invoice that never arrived.
-- name: ListEmailFailures :many
SELECT DISTINCT i.id, i.number FROM invoices i JOIN emails e ON e.invoice_id = i.id
WHERE i.status = 'issued' AND e.status = 'failed' AND NOT e.is_copy
  AND NOT EXISTS (SELECT 1 FROM emails n WHERE n.invoice_id = i.id AND n.created_at > e.created_at AND n.status IN ('sent', 'waiting') AND NOT n.is_copy
      AND (n.kind = 'invoice' OR e.kind = 'reminder'))
ORDER BY i.number;

-- What was sent about unpaid invoices, newest first. "Ours" are the company's
-- own people and addresses.
-- name: ListSendings :many
SELECT e.id, e.invoice_id, e.kind, e.recipient, e.status, e.created_at, e.first_at,
    (lower(e.recipient) IN (lower(s.from_address), lower(s.reply_to), lower(s.copy_to))
        OR EXISTS (SELECT 1 FROM users u WHERE lower(u.email) = lower(e.recipient)))::boolean AS ours
FROM emails e JOIN invoices i ON i.id = e.invoice_id CROSS JOIN email_settings s
WHERE i.status = 'issued' AND NOT e.is_copy AND e.status <> 'cancelled' AND (sqlc.narg(invoice)::bigint IS NULL OR i.id = sqlc.narg(invoice))
ORDER BY e.invoice_id, e.created_at DESC, e.id;

-- Unpaid invoices that could have a reminder, with what decides when.
-- name: ListRemindable :many
SELECT i.id, i.number, i.client_id, i.buyer_name, i.due_on, c.reminders_paused, i.reminders_stopped,
    coalesce(greatest(i.reminders_from, c.reminders_from), '0001-01-01')::date AS starts, c.invoice_email, c.contact_email,
    coalesce((SELECT max(r.day) FROM invoice_reminders r WHERE r.invoice_id = i.id), -1)::integer AS last_day,
    coalesce((SELECT max(r.sent_on) FROM invoice_reminders r WHERE r.invoice_id = i.id), '0001-01-01')::date AS last_sent
FROM invoices i JOIN clients c ON c.id = i.client_id
WHERE i.status = 'issued' AND (sqlc.narg(invoice)::bigint IS NULL OR i.id = sqlc.narg(invoice))
  AND NOT EXISTS (SELECT 1 FROM payments p WHERE p.invoice_id = i.id AND p.status = 'processing')
  AND (SELECT sum(l.amount_pence) FROM invoice_lines l WHERE l.invoice_id = i.id) > 0
ORDER BY i.due_on, i.id;

-- name: AddReminder :execrows
INSERT INTO invoice_reminders (invoice_id, day, sent_on) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: SetInvoiceReminders :exec
UPDATE invoices SET reminders_stopped = $2, reminders_from = $3 WHERE id = $1;

-- Forecasts, alerts and prepaid hours

-- name: WorkedByDay :many
SELECT agreement_id::bigint AS agreement_id, worked_on, counts_in, sum(minutes)::bigint AS minutes
FROM time_entries
WHERE agreement_id = ANY(sqlc.arg(ids)::bigint[]) AND counts_in >= sqlc.arg(since)::date
GROUP BY agreement_id, worked_on, counts_in;

-- name: ListBlocks :many
SELECT b.*, i.status AS invoice_status, i.number AS invoice_number
FROM hour_blocks b LEFT JOIN invoices i ON i.id = b.invoice_id
WHERE b.agreement_id = ANY(sqlc.arg(ids)::bigint[])
ORDER BY b.agreement_id, b.starts_on, b.id;

-- name: CreateBlock :one
INSERT INTO hour_blocks (agreement_id, minutes, price_pence, starts_on, expires_on, invoice_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: DeleteBlock :exec
DELETE FROM hour_blocks WHERE id = $1;

-- name: BlockOfInvoice :one
SELECT * FROM hour_blocks WHERE invoice_id = $1;

-- The agreement that took over from another.
-- name: ReplacementOf :one
SELECT * FROM agreements WHERE replaces_id = $1;

-- name: PullTimeBack :exec
UPDATE time_entries SET counts_in = sqlc.arg(last_month)::date WHERE agreement_id = $1 AND counts_in > sqlc.arg(last_month)::date;

-- Time that was logged late, while its month was closed for a while, does not
-- count in a later one if that month was invoiced elsewhere.
-- name: PutTimeBack :exec
UPDATE time_entries SET counts_in = date_trunc('month', worked_on)::date
WHERE agreement_id = sqlc.arg(agreement_id)::bigint AND worked_on < sqlc.arg(invoiced_from)::date AND counts_in <> date_trunc('month', worked_on)::date;

-- The projects whose time was imported as already billed and counts towards an
-- agreement. They may have moved to others since, which could take it over.
-- name: ShareProjectsOfBilled :many
SELECT id, agreement_id FROM projects
WHERE id IN (SELECT t.project_id FROM time_entries t WHERE t.billed_before AND t.agreement_id = sqlc.arg(agreement_id)::bigint)
ORDER BY id FOR SHARE;

-- For the agreement that replaces another, which its projects move to.
-- name: FreeBilledTime :execrows
UPDATE time_entries t SET agreement_id = NULL, counts_in = date_trunc('month', t.worked_on)::date
WHERE t.billed_before AND t.agreement_id = sqlc.arg(agreement_id)::bigint AND t.worked_on > sqlc.arg(last_day)::date AND t.worked_on <= coalesce(sqlc.narg(next_last)::date, 'infinity')
  AND t.project_id IN (SELECT p.id FROM projects p WHERE p.agreement_id = sqlc.arg(agreement_id)::bigint);

-- Whoever issues the draft has to have seen it.
-- name: RenameTopUp :exec
WITH changed AS (UPDATE invoices SET revision = revision + 1 WHERE id = sqlc.arg(invoice_id)::bigint)
UPDATE invoice_lines SET description = $1 WHERE part_id IN (SELECT p.id FROM invoice_parts p WHERE p.invoice_id = sqlc.arg(invoice_id)::bigint AND p.top_up);

-- What discounts took off the invoices that an agreement's months are on.
-- name: DiscountsOn :one
SELECT coalesce(-sum(l.amount_pence), 0)::bigint FROM invoice_lines l
WHERE l.kind = 'discount' AND l.invoice_id IN (SELECT p.invoice_id FROM invoice_parts p
    WHERE p.agreement_id = $1 AND p.live AND p.month BETWEEN sqlc.arg(first)::date AND sqlc.arg(last)::date);

-- Before its agreement, as when time is imported.
-- name: LockProjectsOf :many
SELECT id FROM projects WHERE agreement_id = sqlc.arg(agreement_id)::bigint ORDER BY id FOR NO KEY UPDATE;

-- name: MoveProjects :many
UPDATE projects SET agreement_id = sqlc.arg(new_id)::bigint WHERE agreement_id = sqlc.arg(old_id)::bigint RETURNING id;

-- name: SetAlertsReady :exec
UPDATE agreements SET alerts_ready = true WHERE id = $1;

-- One that is queued counts as sent, but its email has not gone yet.
-- name: ListAlerts :many
SELECT sqlc.embed(h), EXISTS (SELECT 1 FROM emails e WHERE e.alert_id = h.id AND e.status = 'waiting') AS queued
FROM hour_alerts h WHERE h.agreement_id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY h.id;

-- name: GetAlert :one
SELECT * FROM hour_alerts WHERE id = $1;

-- name: AddAlert :exec
INSERT INTO hour_alerts (agreement_id, period, audience, threshold, state, due_at, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: SettleAlert :execrows
UPDATE hour_alerts SET state = $2 WHERE id = $1 AND state = 'waiting';

-- One that was stopped while its email was already going out went after all.
-- name: AlertWent :exec
UPDATE hour_alerts SET state = 'sent' WHERE id = $1 AND state = 'skipped';

-- name: CancelAlertEmail :execrows
WITH stopped AS (UPDATE emails SET status = 'cancelled' WHERE alert_id = sqlc.arg(id)::bigint AND status = 'waiting' RETURNING id)
UPDATE hour_alerts SET state = 'skipped' WHERE hour_alerts.id = sqlc.arg(id)::bigint AND EXISTS (SELECT 1 FROM stopped);

-- name: DeleteWaitingAlert :exec
DELETE FROM hour_alerts WHERE id = $1 AND state = 'waiting';

-- An alert that turned out not to be true when its email was due, and that
-- nobody had yet. It can go out if it comes true again.
-- name: ForgetAlert :exec
DELETE FROM hour_alerts h WHERE h.id = $1 AND NOT EXISTS (SELECT 1 FROM emails e WHERE e.alert_id = h.id AND e.status = 'sent');

-- Whoever looks after a client, or if nobody does, whoever runs billing.
-- name: AlertRecipients :many
SELECT u.email FROM users u
WHERE u.active AND (
    EXISTS (SELECT 1 FROM client_teams ct WHERE ct.client_id = $1 AND ct.owner_id = u.id)
    OR u.role IN ('manager', 'admin') AND NOT EXISTS (
        SELECT 1 FROM client_teams ct JOIN users o ON o.id = ct.owner_id WHERE ct.client_id = $1 AND o.active))
ORDER BY u.id;

-- name: CancelClientAlerts :exec
UPDATE emails SET status = 'cancelled' FROM hour_alerts h JOIN agreements a ON a.id = h.agreement_id
WHERE emails.status = 'waiting' AND emails.kind = 'hours-client' AND h.id = emails.alert_id AND a.client_id = $1;

-- Extra hours

-- name: AddExtraRequest :one
INSERT INTO extra_requests (agreement_id, first_month, last_month, minutes, included_minutes, rate_pence, message, asked_by, asked_by_name, asked_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id;

-- name: GetExtraRequest :one
SELECT * FROM extra_requests WHERE id = $1;

-- name: ListExtraRequests :many
SELECT * FROM extra_requests WHERE agreement_id = ANY(sqlc.arg(agreement_ids)::bigint[]) ORDER BY id;

-- Only one that is still waiting. Lock the agreement first.
-- name: EndExtraRequest :execrows
UPDATE extra_requests SET status = $2, ended_at = $3, answered_by_name = $4, answered_by_email = $5, note = $6
WHERE id = $1 AND status = 'waiting';

-- name: CancelRequestEmails :exec
UPDATE emails SET status = 'cancelled' WHERE request_id = $1 AND status = 'waiting';

-- Who should have had a request by email, and did not.
-- name: ListUnreached :many
SELECT recipient FROM emails WHERE request_id = $1 AND kind = 'extra-hours' AND status = 'failed' ORDER BY id;

-- name: IsClientsRequest :one
SELECT EXISTS (SELECT 1 FROM extra_requests r JOIN agreements a ON a.id = r.agreement_id WHERE r.id = $1 AND a.client_id = $2);

-- For the dashboard: what is waiting, and what was answered lately.
-- name: ListRecentRequests :many
SELECT r.*, a.name AS agreement_name, c.id AS client_id, c.name AS client_name
FROM extra_requests r JOIN agreements a ON a.id = r.agreement_id JOIN clients c ON c.id = a.client_id
WHERE r.status = 'waiting' OR r.status IN ('agreed', 'declined') AND r.ended_at > sqlc.arg(since)::timestamptz
ORDER BY r.status <> 'waiting', coalesce(r.ended_at, r.asked_at) DESC;

-- Online payment. Lock the invoice before one of its payments.

-- name: GetStripeSettings :one
SELECT * FROM stripe_settings;

-- name: LockStripeSettings :one
SELECT * FROM stripe_settings FOR UPDATE;

-- name: ShareStripeSettings :one
SELECT * FROM stripe_settings FOR SHARE;

-- name: UpdateStripeSettings :exec
UPDATE stripe_settings SET enabled = $1, api_key = $2, webhook_secret = $3, key_hint = $4, live = $5, heard_at = $6, problem = $7;

-- name: StripeHeard :exec
UPDATE stripe_settings SET heard_at = $1;

-- Only if the key is still the one that was tried.
-- name: SetStripeProblem :exec
UPDATE stripe_settings SET problem = $1 WHERE api_key = $2 AND problem <> $1;

-- name: AddPayment :exec
INSERT INTO payments (id, invoice_id, status, amount_pence, opened_by_name, opened_by_email, created_at, expires_at, next_check_at)
VALUES ($1, $2, 'creating', $3, $4, $5, $6, $7, $8);

-- Money that arrived for a payment there is no record of.
-- name: AddUnknownPayment :execrows
INSERT INTO payments (id, session_id, status, amount_pence, created_at, expires_at, finished_at, next_check_at, received, currency, reference, payer_email, problem)
VALUES ($1, $2, 'paid', $3, $4, $4, $4, $4, $3, $5, $6, $7, 'unknown') ON CONFLICT DO NOTHING;

-- name: GetPayment :one
SELECT * FROM payments WHERE id = $1;

-- name: LockPayment :one
SELECT * FROM payments WHERE id = $1 FOR UPDATE;

-- name: LockActivePayment :one
SELECT * FROM payments WHERE invoice_id = $1 AND status IN ('creating', 'open', 'processing') FOR UPDATE;

-- name: UpdatePayment :exec
UPDATE payments SET session_id = $2, status = $3, processing_at = $4, finished_at = $5, next_check_at = $6, checks_failed = $7,
    received = $8, currency = $9, reference = $10, payer_email = $11, problem = $12, dealt_with_at = $13, dealt_with_by = $14
WHERE id = $1;

-- One that has been on its way for too long, or whose page closed long ago,
-- whether or not Stripe answers.
-- name: FlagOldPayments :exec
UPDATE payments SET problem = CASE status WHEN 'open' THEN 'unsure' ELSE 'slow' END
WHERE problem = '' AND (status = 'processing' AND processing_at < sqlc.arg(slow)::timestamptz OR status = 'open' AND expires_at < sqlc.arg(closed)::timestamptz);

-- Nobody was ever given the address of these.
-- name: ClosePaymentsNotOpened :exec
UPDATE payments SET status = 'closed', finished_at = sqlc.arg(now)::timestamptz WHERE status = 'creating' AND created_at < sqlc.arg(before)::timestamptz;

-- Whether anything was paid after Stripe last sent a message, which is noted
-- just before what the message is about.
-- name: MissedMessage :one
SELECT EXISTS (SELECT 1 FROM payments p, stripe_settings s
    WHERE p.status IN ('processing', 'paid') AND greatest(p.processing_at, p.finished_at) > s.heard_at + interval '1 minute' AND greatest(p.processing_at, p.finished_at) < sqlc.arg(before)::timestamptz);

-- name: ListInvoicePayments :many
SELECT * FROM payments WHERE invoice_id = $1 AND (status IN ('processing', 'failed', 'paid') OR problem <> '' AND dealt_with_at IS NULL)
ORDER BY created_at DESC;

-- What became of the last attempt to pay each invoice, leaving out pages that
-- nobody used.
-- name: ListLatestPayments :many
SELECT DISTINCT ON (invoice_id) invoice_id::bigint AS invoice_id, status FROM payments
WHERE status <> 'closed' AND invoice_id = ANY(sqlc.arg(invoice_ids)::bigint[]) ORDER BY invoice_id, created_at DESC;

-- name: ListPaymentsToCheck :many
SELECT * FROM payments WHERE status IN ('creating', 'open', 'processing') AND next_check_at <= $1 ORDER BY next_check_at LIMIT 10;

-- name: ListUnfinishedPayments :many
SELECT * FROM payments WHERE status IN ('creating', 'open', 'processing') ORDER BY created_at;

-- For an invoice that has changed, or for all of them.
-- name: CheckPaymentsNow :execrows
UPDATE payments SET next_check_at = sqlc.arg(now)::timestamptz
WHERE status = 'open' AND (sqlc.narg(invoice)::bigint IS NULL OR invoice_id = sqlc.narg(invoice));

-- Money that marked an invoice as paid, before it was voided after all.
-- name: FlagPaymentsOfVoid :exec
UPDATE payments SET problem = 'void', dealt_with_at = NULL, dealt_with_by = '' WHERE invoice_id = $1 AND status = 'paid' AND NOT undone AND problem IN ('', 'part', 'twice', 'removed');

-- These were about how the invoice was marked, which has changed now.
-- name: ForgetPaymentsLeft :exec
UPDATE payments SET problem = '', dealt_with_at = NULL, dealt_with_by = '' WHERE invoice_id = $1 AND problem IN ('removed', 'unpaid');

-- name: UndoPayments :exec
UPDATE payments SET undone = true WHERE invoice_id = $1 AND status = 'paid';

-- Whether there is money from Stripe for an invoice, as far as anybody knows.
-- name: PaidOnline :one
SELECT EXISTS (SELECT 1 FROM payments WHERE invoice_id = $1 AND status = 'paid' AND NOT undone AND problem IN ('', 'part', 'twice', 'removed'));

-- Whether any that arrived was then said not to count.
-- name: PaymentsUndone :one
SELECT EXISTS (SELECT 1 FROM payments WHERE invoice_id = $1 AND status = 'paid' AND undone);

-- Paid twice, until one of the two was removed in the accounts. It may be that
-- this is the one that was sent back.
-- name: FlagPaymentsLeft :exec
UPDATE payments SET problem = 'removed', dealt_with_at = NULL, dealt_with_by = '' WHERE invoice_id = $1 AND status = 'paid' AND NOT undone AND problem = 'twice';

-- One that somebody has said does not count, now that the invoice is unpaid.
-- name: FlagPaymentsUndone :exec
UPDATE payments SET problem = 'unpaid', dealt_with_at = NULL, dealt_with_by = '' WHERE invoice_id = $1 AND status = 'paid' AND undone AND (problem = '' OR problem IN ('part', 'twice') AND dealt_with_at IS NOT NULL);

-- The accounts say that it was paid. It was paid twice if theirs was removed
-- before, or if the day they give cannot be that of the payment online: before
-- the page was opened, or while the money was on its way. Once somebody has
-- dealt with theirs being removed, only the day counts, if there is one.
-- name: FlagPaymentsTwice :execrows
UPDATE payments SET problem = 'twice', dealt_with_at = NULL, dealt_with_by = ''
WHERE invoice_id = $1 AND status = 'paid' AND NOT undone AND (problem = 'removed' AND (dealt_with_at IS NULL OR sqlc.narg(day)::timestamptz IS NULL)
    OR problem IN ('', 'removed') AND (created_at >= sqlc.narg(day_after)::timestamptz OR processing_at < sqlc.narg(day)::timestamptz AND finished_at >= sqlc.narg(day_after)));

-- Whether a payment page or a reminder would ask for too much. What was paid in accounts
-- that are no longer connected still counts.
-- name: MuchPaidInBooks :one
SELECT EXISTS (
    SELECT 1 FROM book_invoices b WHERE b.invoice_id = $1 AND b.state = 'sent'
      AND (b.seen NOT IN ('paid', 'void') AND b.paid_pence > 0 OR b.seen = 'void' AND b.book_id = (SELECT a.book_id FROM accounting a))
);

-- name: ListPaymentProblems :many
SELECT p.*, i.number, coalesce(i.buyer_name, '') AS buyer_name, coalesce(i.status, '') AS invoice_status FROM payments p LEFT JOIN invoices i ON i.id = p.invoice_id
WHERE p.problem <> '' AND p.dealt_with_at IS NULL
  -- One that failed matters until somebody marks the invoice, or tries again.
  AND (p.problem NOT IN ('failed', 'marked') OR i.status = CASE p.problem WHEN 'failed' THEN 'issued' ELSE 'paid' END AND NOT EXISTS (
      SELECT 1 FROM payments n WHERE n.invoice_id = p.invoice_id AND n.created_at > p.created_at AND n.status IN ('processing', 'failed', 'paid')))
ORDER BY p.created_at;

-- What people cost. Only for admins.

-- name: ListCosts :many
SELECT * FROM person_costs ORDER BY user_id, from_date;

-- name: PutCost :exec
INSERT INTO person_costs (user_id, from_date, hour_pence) VALUES ($1, $2, $3)
ON CONFLICT (user_id, from_date) DO UPDATE SET hour_pence = excluded.hour_pence;

-- name: DeleteCost :execrows
DELETE FROM person_costs WHERE user_id = $1 AND from_date = $2;

-- name: ListPeopleWithTime :many
SELECT id, name, active FROM users u
WHERE active OR EXISTS (SELECT 1 FROM time_entries t WHERE t.user_id = u.id) ORDER BY NOT active, lower(name), id;

-- name: TimeForProfit :many
SELECT p.client_id, t.agreement_id, t.user_id, t.worked_on, sum(t.minutes)::bigint AS minutes
FROM time_entries t JOIN projects p ON p.id = t.project_id
WHERE t.counts_in BETWEEN sqlc.arg(from_month) AND sqlc.arg(to_month)
GROUP BY 1, 2, 3, 4;

-- Agreements with time that counts in other months.
-- name: ListWorkedOutside :many
SELECT DISTINCT agreement_id::bigint AS agreement_id FROM time_entries
WHERE agreement_id IS NOT NULL AND counts_in NOT BETWEEN sqlc.arg(from_month) AND sqlc.arg(to_month);

-- What each part of an invoice charged, with what the invoice has besides:
-- added lines, less discounts. Void ones are left out.
-- name: ListCharged :many
SELECT i.id, i.client_id, i.status, i.issued_on, p.agreement_id, p.month, p.top_up, (p.drafted_at IS NULL)::boolean AS waiting,
    coalesce((SELECT sum(l.amount_pence) FROM invoice_lines l WHERE l.part_id = p.id), 0)::bigint AS charged,
    coalesce((SELECT sum(l.amount_pence) FROM invoice_lines l WHERE l.invoice_id = i.id AND l.part_id IS NULL), 0)::bigint AS besides
FROM invoices i JOIN invoice_parts p ON p.invoice_id = i.id
WHERE i.status <> 'void' ORDER BY i.id, p.position, p.id;

-- Closed months whose invoice was voided, and that are on no other.
-- name: ListReleased :many
SELECT DISTINCT p.agreement_id, x.month FROM invoice_parts p
JOIN periods x ON x.agreement_id = p.agreement_id AND x.month = p.month AND x.closed_at = p.drafted_at
WHERE NOT p.live AND x.month BETWEEN sqlc.arg(from_month) AND sqlc.arg(to_month)
  AND NOT EXISTS (SELECT 1 FROM invoice_parts o WHERE o.agreement_id = p.agreement_id AND o.month = p.month AND o.live);

-- Weeks, timers and calendars

-- name: GetTimeSettings :one
SELECT * FROM time_settings;

-- name: LockTimeSettings :one
SELECT * FROM time_settings FOR UPDATE;

-- name: ShareTimeSettings :one
SELECT * FROM time_settings FOR SHARE;

-- name: UpdateTimeSettings :exec
UPDATE time_settings SET approval = $1, approval_from = $2, week_minutes = $3, nudges = $4, nudges_from = $5,
    nudges_skip = $6, timers = $7, calendars = $8;

-- name: HoldNudges :exec
UPDATE time_settings SET nudges_from = $1;

-- name: ListExpectedHours :many
SELECT * FROM expected_hours ORDER BY user_id;

-- name: PutExpectedHours :exec
INSERT INTO expected_hours (user_id, week_minutes, nudges_from) VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE SET week_minutes = excluded.week_minutes, nudges_from = excluded.nudges_from;

-- name: DeleteExpectedHours :exec
DELETE FROM expected_hours WHERE user_id = $1;

-- Changing somebody's time, week, timer or calendar takes this first, and an
-- agreement's lock after it, so that no two changes wait for each other.
-- name: LockPerson :one
SELECT * FROM users WHERE id = $1 FOR NO KEY UPDATE;

-- name: LockPeople :many
SELECT id FROM users WHERE id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY id FOR NO KEY UPDATE;

-- name: OwnerOfTime :one
SELECT user_id FROM time_entries WHERE id = $1;

-- People with an account, and what decides the hours expected of them.
-- name: ListWorkers :many
SELECT u.id, u.name, u.email, u.created_at, e.week_minutes AS own_minutes, coalesce(e.nudges_from, '0001-01-01')::date AS own_from,
    EXISTS (SELECT 1 FROM project_members m JOIN projects p ON p.id = m.project_id WHERE m.user_id = u.id AND p.active) AS on_project,
    coalesce((SELECT min(m.added_on) FROM project_members m JOIN projects p ON p.id = m.project_id WHERE m.user_id = u.id AND p.active), '0001-01-01')::date AS on_since
FROM users u LEFT JOIN expected_hours e ON e.user_id = u.id
WHERE u.active AND (sqlc.narg(user_id)::bigint IS NULL OR u.id = sqlc.narg(user_id))
  AND (sqlc.narg(led_by)::bigint IS NULL OR EXISTS (SELECT 1 FROM team_members l JOIN team_members m ON m.team_id = l.team_id
      WHERE l.user_id = sqlc.narg(led_by) AND l.lead AND m.user_id = u.id))
ORDER BY lower(u.name), u.id;

-- Weeks, or parts of them, that have time in them or were submitted. With
-- "waiting", only those that need approval and do not have it. "covered" is
-- whether all the time is for clients of the viewer's teams, on their
-- projects, or internal. "version" changes with the time.
-- name: ListWeeks :many
WITH worked AS (
    SELECT t.user_id, greatest(date_trunc('week', t.worked_on::timestamp), date_trunc('month', t.worked_on::timestamp))::date AS first_day,
        sum(t.minutes)::bigint AS minutes,
        coalesce(sum(t.minutes) FILTER (WHERE t.agreement_id IS NOT NULL), 0)::bigint AS billable,
        coalesce(sum(t.minutes) FILTER (WHERE x.month IS NOT NULL), 0)::bigint AS locked,
        bool_and(p.client_id IS NULL
            OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.user_id = sqlc.arg(viewer))
            OR EXISTS (SELECT 1 FROM client_teams c JOIN team_members m ON m.team_id = c.team_id
                WHERE c.client_id = p.client_id AND m.user_id = sqlc.arg(viewer))) AS covered,
        md5(jsonb_agg(jsonb_build_array(t.id, t.project_id, t.worked_on, t.minutes, t.agreement_id IS NULL, t.description) ORDER BY t.id)::text) AS version
    FROM time_entries t
    JOIN projects p ON p.id = t.project_id
    LEFT JOIN periods x ON x.agreement_id = t.agreement_id AND x.month = t.counts_in
    WHERE (sqlc.narg(user_id)::bigint IS NULL OR t.user_id = sqlc.narg(user_id))
      AND t.worked_on BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
      -- What cannot be waiting, such as years of weeks from before one late change, is left out before it is added up.
      AND (NOT sqlc.arg(waiting)::boolean OR (
          (t.worked_on >= sqlc.arg(starts)::date
              OR (t.user_id, greatest(date_trunc('week', t.worked_on::timestamp), date_trunc('month', t.worked_on::timestamp))::date) IN (SELECT l.user_id, l.first_day FROM timesheets l WHERE l.late))
          AND (t.user_id, greatest(date_trunc('week', t.worked_on::timestamp), date_trunc('month', t.worked_on::timestamp))::date) NOT IN (SELECT a.user_id, a.first_day FROM timesheets a WHERE a.status = 'approved')))
    GROUP BY 1, 2
), weeks AS (
    SELECT coalesce(w.user_id, s.user_id) AS user_id, coalesce(w.first_day, s.first_day) AS first_day,
        coalesce(w.minutes, 0) AS minutes, coalesce(w.billable, 0) AS billable, coalesce(w.locked, 0) AS locked,
        coalesce(w.covered, true) AS covered, coalesce(w.version, '') AS version,
        coalesce(s.status, 'open') AS status, coalesce(s.changed, false) AS changed, coalesce(s.late, false) AS late,
        coalesce(s.note, '') AS note, coalesce(s.reason, '') AS reason, s.submitted_at, s.decided_by
    FROM worked w FULL JOIN timesheets s ON s.user_id = w.user_id AND s.first_day = w.first_day
)
SELECT w.user_id::bigint AS user_id, u.name, u.active, w.first_day::date AS first_day, w.minutes::bigint AS minutes, w.billable::bigint AS billable,
    w.locked::bigint AS locked, w.covered::boolean AS covered, w.version::text AS version, w.status::text AS status, w.changed::boolean AS changed,
    w.late::boolean AS late, w.note::text AS note, w.reason::text AS reason, w.submitted_at, coalesce(d.name, '') AS decided_by
FROM weeks w JOIN users u ON u.id = w.user_id LEFT JOIN users d ON d.id = w.decided_by
WHERE (sqlc.narg(user_id)::bigint IS NULL OR w.user_id = sqlc.narg(user_id))
  AND w.first_day BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
  AND (NOT sqlc.arg(waiting)::boolean OR w.status <> 'approved' AND (w.late OR w.first_day >= sqlc.arg(starts)::date))
  AND (sqlc.narg(led_by)::bigint IS NULL OR EXISTS (SELECT 1 FROM team_members l JOIN team_members m ON m.team_id = l.team_id
      WHERE l.user_id = sqlc.narg(led_by) AND l.lead AND m.user_id = w.user_id))
ORDER BY w.first_day, lower(u.name), u.id;

-- name: EarliestLateWeek :one
SELECT coalesce(min(s.first_day), '9999-12-31'::date)::date AS first_day FROM timesheets s
WHERE s.late AND s.status <> 'approved' AND (s.status <> 'open' OR EXISTS (SELECT 1 FROM time_entries t
    WHERE t.user_id = s.user_id AND t.worked_on BETWEEN s.first_day AND s.first_day + 6));

-- name: ListApprovedLately :many
SELECT s.user_id, u.name, s.first_day FROM timesheets s
JOIN users u ON u.id = s.user_id
WHERE s.status = 'approved' AND s.decided_at >= sqlc.arg(since) AND s.user_id <> sqlc.arg(viewer)
  AND (s.late OR s.first_day >= sqlc.arg(starts))
  AND (sqlc.arg(anybody)::boolean OR s.decided_by = sqlc.arg(viewer))
  AND NOT EXISTS (SELECT 1 FROM time_entries t LEFT JOIN periods x ON x.agreement_id = t.agreement_id AND x.month = t.counts_in
      WHERE t.user_id = s.user_id AND t.agreement_id IS NOT NULL
        AND t.worked_on BETWEEN s.first_day
            AND least(date_trunc('week', s.first_day::timestamp) + interval '6 days', date_trunc('month', s.first_day::timestamp) + interval '1 month - 1 day')::date
      HAVING bool_and(x.month IS NOT NULL))
ORDER BY s.decided_at DESC, lower(u.name), s.first_day LIMIT 500;

-- name: ListTimesheets :many
SELECT user_id, first_day, status FROM timesheets
WHERE first_day >= $1 AND (sqlc.narg(user_id)::bigint IS NULL OR user_id = sqlc.narg(user_id));

-- name: GetTimesheet :one
SELECT * FROM timesheets WHERE user_id = $1 AND first_day = $2;

-- name: PutTimesheet :exec
INSERT INTO timesheets (user_id, first_day, status, changed, late, note, submitted_at, reason, decided_by, decided_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (user_id, first_day) DO UPDATE SET status = excluded.status, changed = excluded.changed, late = excluded.late,
    note = excluded.note, submitted_at = excluded.submitted_at, reason = excluded.reason, decided_by = excluded.decided_by, decided_at = excluded.decided_at;

-- name: ForgetLateWeeks :exec
UPDATE timesheets SET late = false WHERE late;

-- Who could approve a week: managers, and leads of a team the person is on if
-- they can see everything in it. The person themselves may be one of them.
-- name: ListApprovers :many
SELECT u.id, u.name FROM users u
WHERE u.active AND (u.role <> 'member' OR (
    EXISTS (SELECT 1 FROM team_members l JOIN team_members m ON m.team_id = l.team_id
        WHERE l.user_id = u.id AND l.lead AND m.user_id = sqlc.arg(user_id))
    AND NOT EXISTS (SELECT 1 FROM time_entries t JOIN projects p ON p.id = t.project_id
        WHERE t.user_id = sqlc.arg(user_id) AND t.worked_on BETWEEN sqlc.arg(first_day)::date AND sqlc.arg(last_day)::date AND p.client_id IS NOT NULL
          AND NOT EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.user_id = u.id)
          AND NOT EXISTS (SELECT 1 FROM client_teams c JOIN team_members m ON m.team_id = c.team_id
              WHERE c.client_id = p.client_id AND m.user_id = u.id))))
ORDER BY (u.role = 'member') DESC, (u.role = 'manager') DESC, lower(u.name), u.id;

-- Weeks with time that counts in a month and is not approved.
-- name: ListUnapproved :many
SELECT DISTINCT t.user_id, u.name, w.first_day::date AS first_day, coalesce(s.status, 'open')::text AS status
FROM time_entries t
JOIN users u ON u.id = t.user_id
CROSS JOIN LATERAL (SELECT greatest(date_trunc('week', t.worked_on::timestamp), date_trunc('month', t.worked_on::timestamp))::date AS first_day) w
LEFT JOIN timesheets s ON s.user_id = t.user_id AND s.first_day = w.first_day
WHERE t.agreement_id = sqlc.arg(agreement_id) AND t.counts_in BETWEEN sqlc.arg(first_month)::date AND sqlc.arg(last_month)::date
  AND coalesce(s.status, 'open') <> 'approved' AND (coalesce(s.late, false) OR w.first_day >= sqlc.arg(starts)::date)
ORDER BY 3, 2, 1;

-- People on the projects of some agreements, each with days to look at, who have
-- not submitted a week in them. A week whose billable time is all in closed
-- months is finished. Projects move on to an agreement that takes over, and to
-- any after that.
-- name: ListUnsubmitted :many
WITH RECURSIVE asked AS (
    SELECT unnest(sqlc.arg(agreement_ids)::bigint[]) AS id, unnest(sqlc.arg(first_days)::date[]) AS first_day, unnest(sqlc.arg(last_days)::date[]) AS last_day
), later AS (
    SELECT k.id AS asked, k.id FROM asked k
    UNION ALL SELECT l.asked, g.id FROM agreements g JOIN later l ON g.replaces_id = l.id
), weeks AS (
    SELECT k.id AS asked, greatest(date_trunc('week', d.day), date_trunc('month', d.day))::date AS first_day, max(d.day)::date AS last_workday
    FROM asked k CROSS JOIN generate_series(k.first_day::timestamp, k.last_day::timestamp, interval '1 day') AS d(day)
    WHERE extract(isodow FROM d.day) < 6
    GROUP BY 1, 2
), expected AS (
    SELECT DISTINCT l.asked, m.user_id, w.first_day
    FROM later l
    JOIN projects p ON p.agreement_id = l.id AND p.active
    JOIN project_members m ON m.project_id = p.id
    JOIN users u ON u.id = m.user_id AND u.active
    JOIN weeks w ON w.asked = l.asked AND w.last_workday >= greatest(u.created_at::date, m.added_on)
), finished AS (
    SELECT t.user_id, greatest(date_trunc('week', t.worked_on::timestamp), date_trunc('month', t.worked_on::timestamp))::date AS first_day
    FROM time_entries t LEFT JOIN periods x ON x.agreement_id = t.agreement_id AND x.month = t.counts_in
    WHERE t.agreement_id IS NOT NULL AND t.worked_on BETWEEN (SELECT min(w.first_day) FROM weeks w) AND (SELECT max(w.first_day) + 6 FROM weeks w)
    GROUP BY 1, 2 HAVING bool_and(x.month IS NOT NULL)
)
SELECT e.asked::bigint AS agreement_id, lower(u.name) AS sorted, u.id, u.name, e.first_day::date AS first_day, coalesce(s.status, 'open')::text AS status
FROM expected e
JOIN users u ON u.id = e.user_id
LEFT JOIN timesheets s ON s.user_id = e.user_id AND s.first_day = e.first_day
LEFT JOIN finished f ON f.user_id = e.user_id AND f.first_day = e.first_day
WHERE f.user_id IS NULL AND coalesce(s.status, 'open') NOT IN ('submitted', 'approved')
  AND NOT EXISTS (SELECT 1 FROM expected_hours h WHERE h.user_id = e.user_id AND h.week_minutes = 0)
ORDER BY 1, 2, 3, 5;

-- name: MinutesByDay :many
SELECT worked_on, sum(minutes)::bigint AS minutes FROM time_entries
WHERE user_id = $1 AND worked_on BETWEEN sqlc.arg(from_day) AND sqlc.arg(to_day) GROUP BY worked_on ORDER BY worked_on;

-- name: AddNudge :execrows
INSERT INTO nudges (user_id, week) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListNudged :many
SELECT user_id FROM nudges WHERE week = $1;

-- name: DeleteOldNudges :exec
DELETE FROM nudges WHERE week < $1;

-- name: CancelWeekEmails :exec
UPDATE emails SET status = 'cancelled' WHERE status = 'waiting' AND kind = $1 AND user_id = $2 AND week = $3;

-- name: CountWeekEmails :one
SELECT count(*) FROM emails
WHERE lower(recipient) = lower($1) AND kind = $2 AND user_id = $3 AND week = $4 AND status <> 'cancelled' AND created_at > sqlc.arg(since);

-- name: AddWeekEmail :exec
INSERT INTO emails (kind, recipient, user_id, week, next_at, created_at, first_at) VALUES ($1, $2, $3, $4, $5, $5, $5);

-- name: GetTimer :one
SELECT * FROM timers WHERE user_id = $1;

-- name: StartTimer :execrows
INSERT INTO timers (user_id, started_at, started_on, project_id, description, billable) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT DO NOTHING;

-- name: UpdateTimer :execrows
UPDATE timers SET project_id = $3, description = $4, billable = $5 WHERE user_id = $1 AND id = $2;

-- name: DeleteTimer :execrows
DELETE FROM timers WHERE user_id = $1 AND id = $2;

-- name: GetCalendar :one
SELECT * FROM calendars WHERE user_id = $1;

-- name: AddCalendar :exec
INSERT INTO calendars (user_id, address, site, read_at) VALUES ($1, $2, $3, $4);

-- name: DeleteCalendar :execrows
DELETE FROM calendars WHERE user_id = $1;

-- name: DeleteCalendars :exec
DELETE FROM calendars;

-- name: CalendarRead :execrows
UPDATE calendars SET read_at = $2 WHERE id = $1;

-- name: ListMeetings :many
SELECT m.meeting, m.series, m.entry_id, coalesce(t.worked_on, '0001-01-01')::date AS worked_on
FROM meetings m LEFT JOIN time_entries t ON t.id = m.entry_id
WHERE m.user_id = $1 AND m.series = ANY(sqlc.arg(series)::bytea[]);

-- Time with one of some descriptions that did not come from a calendar.
-- name: ListLoggedByHand :many
SELECT t.worked_on, lower(t.description)::text AS description FROM time_entries t
WHERE t.user_id = sqlc.arg(user_id) AND t.worked_on >= sqlc.arg(since) AND lower(t.description) = ANY(sqlc.arg(descriptions)::text[])
  AND NOT EXISTS (SELECT 1 FROM meetings m WHERE m.entry_id = t.id);

-- name: CountIgnored :one
SELECT count(*) FROM meetings WHERE user_id = $1 AND entry_id IS NULL;

-- Forgets what one person has ignored, or everybody.
-- name: ForgetIgnored :exec
DELETE FROM meetings WHERE entry_id IS NULL AND (sqlc.narg(user_id)::bigint IS NULL OR user_id = sqlc.narg(user_id));

-- One that is already in the time log stays with that entry.
-- name: PutMeeting :execrows
INSERT INTO meetings (user_id, meeting, series, entry_id) VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, series, meeting) DO UPDATE SET entry_id = excluded.entry_id WHERE meetings.entry_id IS NULL;

-- name: RestoreMeeting :exec
DELETE FROM meetings WHERE user_id = $1 AND series = $2 AND meeting = $3 AND entry_id IS NULL;

-- What was last logged for each series, on projects the person can still use.
-- name: LastOfSeries :many
SELECT DISTINCT ON (m.series) m.series, t.project_id, (t.agreement_id IS NOT NULL AND p.agreement_id IS NOT NULL)::boolean AS billable
FROM meetings m JOIN time_entries t ON t.id = m.entry_id JOIN projects p ON p.id = t.project_id
WHERE m.user_id = sqlc.arg(user_id) AND m.series = ANY(sqlc.arg(series)::bytea[]) AND p.active
  AND (sqlc.arg(any_project)::boolean OR EXISTS (SELECT 1 FROM project_members x WHERE x.project_id = p.id AND x.user_id = m.user_id))
ORDER BY m.series, t.worked_on DESC, t.id DESC;

-- The same for descriptions.
-- name: LastOfDescriptions :many
SELECT DISTINCT ON (lower(t.description)) lower(t.description)::text AS description, t.project_id,
    (t.agreement_id IS NOT NULL AND p.agreement_id IS NOT NULL)::boolean AS billable
FROM time_entries t JOIN projects p ON p.id = t.project_id
WHERE t.user_id = sqlc.arg(user_id) AND t.worked_on >= sqlc.arg(since) AND lower(t.description) = ANY(sqlc.arg(descriptions)::text[]) AND p.active
  AND (sqlc.arg(any_project)::boolean OR EXISTS (SELECT 1 FROM project_members x WHERE x.project_id = p.id AND x.user_id = t.user_id))
ORDER BY lower(t.description), t.worked_on DESC, t.id DESC;

-- Connections: import

-- One import at a time, so that a file sent twice is seen twice.
-- name: LockImports :exec
SELECT pg_advisory_xact_lock(76001);

-- name: AddImport :one
INSERT INTO imports (kind, file, added, by_name, created_at) VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- name: LockImport :one
SELECT * FROM imports WHERE id = $1 FOR UPDATE;

-- name: ListImports :many
SELECT i.*, (SELECT count(*) FROM time_entries t WHERE t.import_id = i.id) AS remaining,
    EXISTS (SELECT 1 FROM time_entries t JOIN periods p ON p.agreement_id = t.agreement_id AND p.month = t.counts_in WHERE t.import_id = i.id) AS locked
FROM imports i
WHERE i.id IN (SELECT n.id FROM imports n ORDER BY n.id DESC LIMIT 20)
    OR i.kind = 'time' AND i.undone_at IS NULL AND i.created_at > sqlc.arg(since)::timestamptz
ORDER BY i.id DESC;

-- name: LockAgreements :many
SELECT id FROM agreements WHERE id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY id FOR UPDATE;

-- name: ShareProjects :many
SELECT id FROM projects ORDER BY id FOR SHARE;

-- name: ListImportedAgreements :many
SELECT DISTINCT agreement_id::bigint FROM time_entries WHERE import_id = $1 AND agreement_id IS NOT NULL;

-- name: ImportIsLocked :one
SELECT EXISTS (SELECT 1 FROM time_entries t JOIN periods p ON p.agreement_id = t.agreement_id AND p.month = t.counts_in WHERE t.import_id = $1);

-- name: ListImportedDays :many
SELECT DISTINCT user_id, worked_on FROM time_entries WHERE import_id = $1 ORDER BY 1, 2;

-- name: DeleteImportedTime :execrows
DELETE FROM time_entries WHERE import_id = $1;

-- name: SetImportUndone :exec
UPDATE imports SET undone_at = $2 WHERE id = $1;

-- name: ListImportKeys :many
SELECT import_key FROM time_entries WHERE import_key = ANY(sqlc.arg(keys)::bytea[]);

-- Time that was typed in by hand, for finding what is already there.
-- name: ListUnkeyedTime :many
SELECT id, user_id, project_id, worked_on, minutes, description FROM time_entries
WHERE import_key IS NULL AND project_id = ANY(sqlc.arg(projects)::bigint[]) AND worked_on BETWEEN sqlc.arg(from_date) AND sqlc.arg(to_date)
ORDER BY id;

-- name: SetImportKeys :exec
UPDATE time_entries t SET import_key = x.key
FROM (SELECT unnest(sqlc.arg(ids)::bigint[]) AS id, unnest(sqlc.arg(keys)::bytea[]) AS key) x WHERE t.id = x.id;

-- An agreement of 0 means none.
-- name: ImportTime :exec
INSERT INTO time_entries (user_id, project_id, agreement_id, worked_on, counts_in, minutes, description, import_id, import_key, billed_before)
SELECT x.user_id, x.project_id, nullif(x.agreement_id, 0), x.worked_on, date_trunc('month', x.worked_on)::date, x.minutes, x.description,
    sqlc.arg(import_id)::bigint, x.key, x.billed_before
FROM (SELECT unnest(sqlc.arg(users)::bigint[]) AS user_id, unnest(sqlc.arg(projects)::bigint[]) AS project_id,
    unnest(sqlc.arg(agreements)::bigint[]) AS agreement_id, unnest(sqlc.arg(days)::date[]) AS worked_on,
    unnest(sqlc.arg(minutes)::bigint[]) AS minutes, unnest(sqlc.arg(descriptions)::text[]) AS description,
    unnest(sqlc.arg(keys)::bytea[]) AS key, unnest(sqlc.arg(billed_before)::boolean[]) AS billed_before) x;

-- Connections: API keys

-- name: ListKeys :many
SELECT k.*, coalesce(u.name, '') AS made_by, coalesce(u.active, false) AS maker_active
FROM api_keys k LEFT JOIN users u ON u.id = k.created_by ORDER BY lower(k.name);

-- name: CountKeys :one
SELECT count(*) FROM api_keys;

-- name: CreateKey :one
INSERT INTO api_keys (name, hash, ending, permissions, last_day, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: DeleteKey :one
DELETE FROM api_keys WHERE id = $1 RETURNING name;

-- name: GetKeyByHash :one
SELECT * FROM api_keys WHERE hash = $1;

-- name: LockKeys :exec
LOCK TABLE api_keys IN SHARE ROW EXCLUSIVE MODE;

-- name: LockProject :one
SELECT * FROM projects WHERE id = $1 FOR NO KEY UPDATE;

-- name: CountTheseUsers :one
SELECT count(*) FROM users WHERE id = ANY(sqlc.arg(ids)::bigint[]);

-- name: ListProjectMembers :many
SELECT user_id FROM project_members WHERE project_id = $1 ORDER BY user_id;

-- name: TouchKey :exec
UPDATE api_keys SET last_used_at = sqlc.arg(now)::timestamptz
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < sqlc.arg(now)::timestamptz - interval '1 minute');

-- Connections: webhooks

-- name: LockWebhooks :exec
LOCK TABLE webhooks IN SHARE ROW EXCLUSIVE MODE;

-- name: CountWebhooks :one
SELECT count(*) FROM webhooks;

-- The latest message that was tried says whether the address works.
-- name: ListWebhooks :many
SELECT w.id, w.url, w.events, w.enabled, w.created_at, coalesce(m.status, '') AS last_status, coalesce(m.answer, 0)::integer AS last_answer,
    coalesce(m.problem, '') AS last_problem, m.tried_at AS last_tried_at
FROM webhooks w LEFT JOIN LATERAL (
    SELECT * FROM webhook_messages x WHERE x.webhook_id = w.id AND x.tried_at IS NOT NULL AND (x.status <> 'waiting' OR x.problem <> '')
    ORDER BY x.tried_at DESC, x.id DESC LIMIT 1
) m ON true
ORDER BY w.id;

-- name: GetWebhook :one
SELECT * FROM webhooks WHERE id = $1;

-- name: LockWebhook :one
SELECT * FROM webhooks WHERE id = $1 FOR UPDATE;

-- name: CreateWebhook :one
INSERT INTO webhooks (url, events, enabled, secret, created_at) VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- name: UpdateWebhook :exec
UPDATE webhooks SET url = $2, events = $3, enabled = $4 WHERE id = $1;

-- name: SetWebhookSecret :exec
UPDATE webhooks SET secret = $2 WHERE id = $1;

-- name: DeleteWebhook :exec
DELETE FROM webhooks WHERE id = $1;

-- name: Announce :exec
INSERT INTO webhook_messages (webhook_id, message_id, event, body, next_at, created_at)
SELECT w.id, sqlc.arg(message_id), sqlc.arg(event)::text, sqlc.arg(body), sqlc.arg(now), sqlc.arg(now)
FROM webhooks w WHERE w.enabled AND sqlc.arg(event)::text = ANY(w.events) ORDER BY w.id FOR SHARE;

-- name: AddWebhookMessage :exec
INSERT INTO webhook_messages (webhook_id, message_id, event, body, next_at, created_at) VALUES ($1, $2, $3, $4, $5, $5);

-- Addresses with something to send now.
-- name: ListWebhooksDue :many
SELECT w.id FROM webhooks w WHERE w.enabled
    AND EXISTS (SELECT 1 FROM webhook_messages m WHERE m.webhook_id = w.id AND m.status = 'waiting' AND m.next_at <= $1) ORDER BY w.id;

-- name: ClaimWebhookMessage :one
UPDATE webhook_messages SET attempts = attempts + 1, next_at = sqlc.arg(until)::timestamptz, tried_at = sqlc.arg(now)::timestamptz
WHERE id = (
    SELECT m.id FROM webhook_messages m WHERE m.webhook_id = $1 AND m.status = 'waiting' AND m.next_at <= sqlc.arg(now)::timestamptz
    ORDER BY m.next_at, m.id LIMIT 1 FOR UPDATE SKIP LOCKED
) RETURNING *;

-- name: FinishWebhookMessage :exec
UPDATE webhook_messages SET status = $3, next_at = $4, answer = $5, problem = $6 WHERE id = $1 AND attempts = $2 AND status = 'waiting';

-- name: CancelWebhookMessages :exec
UPDATE webhook_messages SET status = 'cancelled', problem = 'The address was turned off before it went.' WHERE webhook_id = $1 AND status = 'waiting';

-- For a server that has connections turned off.
-- name: CancelAllWebhookMessages :exec
UPDATE webhook_messages SET status = 'cancelled', problem = 'Connections are turned off on the server.' WHERE status = 'waiting';

-- Nothing old goes out after a long stop.
-- name: ExpireWebhookMessages :exec
UPDATE webhook_messages SET status = 'failed', problem = CASE WHEN problem = '' THEN 'It could not be sent within a day.' ELSE problem END
WHERE status = 'waiting' AND created_at < sqlc.arg(before)::timestamptz AND next_at <= sqlc.arg(now)::timestamptz;

-- name: DeleteOldWebhookMessages :exec
DELETE FROM webhook_messages WHERE created_at < $1 AND status <> 'waiting';

-- Tries again now what waits for its next try. Anything that is due within a
-- minute may be on its way already, so it is left.
-- name: HurryWebhookMessages :exec
UPDATE webhook_messages SET next_at = sqlc.arg(now) WHERE webhook_id = $1 AND status = 'waiting' AND next_at > tried_at + interval '2 minutes'
  AND (sqlc.narg(message)::bigint IS NULL OR id = sqlc.narg(message));

-- name: ListWebhookMessages :many
SELECT * FROM webhook_messages WHERE webhook_id = $1 AND (sqlc.narg(before)::bigint IS NULL OR id < sqlc.narg(before)) ORDER BY id DESC LIMIT 51;

-- name: GetWebhookMessage :one
SELECT * FROM webhook_messages WHERE id = $1 AND webhook_id = $2;

-- Connections: accounting

-- name: GetAccounting :one
SELECT * FROM accounting;

-- name: LockAccounting :one
SELECT * FROM accounting FOR UPDATE;

-- Nobody can disconnect before the transaction ends.
-- name: ShareAccounting :one
SELECT * FROM accounting FOR SHARE;

-- name: SetAccountingApp :exec
UPDATE accounting SET provider = $1, client_id = $2, client_secret = $3, sandbox = $4;

-- name: PutBook :one
INSERT INTO books (provider, org_id, name) VALUES ($1, $2, $3)
ON CONFLICT (provider, org_id) DO UPDATE SET name = excluded.name RETURNING *;

-- name: GetBook :one
SELECT * FROM books WHERE id = $1;

-- name: UpdateBook :exec
UPDATE books SET account = $2, account_name = $3, taxes = $4, send = $5 WHERE id = $1;

-- name: ConnectBook :exec
UPDATE accounting SET connection = connection + 1, book_id = $1, remote_id = $2, access_token = $3, access_until = $4, refresh_token = $5,
    signed_out = false, checked_at = NULL, next_check_at = $6, problem = '', retry_at = NULL;

-- name: DisconnectBook :exec
UPDATE accounting SET connection = connection + 1, book_id = NULL, remote_id = '', access_token = NULL, access_until = NULL, refresh_token = NULL,
    signed_out = false, checked_at = NULL, next_check_at = NULL, problem = '', retry_at = NULL;

-- name: SetTokens :execrows
UPDATE accounting SET access_token = $2, access_until = $3, refresh_token = $4 WHERE connection = $1;

-- Payments are looked for at the next try, which finds out whether the problem
-- has gone.
-- name: SetAccountingProblem :exec
UPDATE accounting SET problem = $2, retry_at = $3, signed_out = $4, next_check_at = LEAST(next_check_at, $3) WHERE connection = $1;

-- name: ClaimCheck :execrows
UPDATE accounting SET next_check_at = sqlc.arg(until)::timestamptz
WHERE connection = $1 AND book_id IS NOT NULL AND next_check_at <= sqlc.arg(now)::timestamptz;

-- name: CheckSoon :exec
UPDATE accounting SET next_check_at = $1 WHERE book_id IS NOT NULL;

-- name: SetChecked :exec
UPDATE accounting SET checked_at = $2, next_check_at = $3 WHERE connection = $1;

-- name: GetBookContact :one
SELECT * FROM book_contacts WHERE book_id = $1 AND client_id = $2;

-- name: PutBookContact :exec
INSERT INTO book_contacts (book_id, client_id, remote_id, name) VALUES ($1, $2, $3, $4)
ON CONFLICT (book_id, client_id) DO UPDATE SET remote_id = excluded.remote_id, name = excluded.name;

-- name: AddBookContact :exec
INSERT INTO book_contacts (book_id, client_id, remote_id, name) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- Asking again for one that stopped starts it again. One that is there, or may
-- be, is left alone.
-- name: QueueBookInvoice :exec
INSERT INTO book_invoices (book_id, invoice_id, next_at, add_client) VALUES ($1, $2, $3, $4)
ON CONFLICT (book_id, invoice_id) DO UPDATE SET state = 'waiting', problem = '', remedy = '', next_at = excluded.next_at, add_client = excluded.add_client
WHERE book_invoices.state IN ('waiting', 'stopped');

-- Those that no person has to choose anything for, once the settings change.
-- name: RequeueBookInvoices :exec
UPDATE book_invoices SET state = 'waiting', problem = '', next_at = $2 WHERE book_id = $1 AND state = 'stopped' AND remedy = '';

-- Those of one client that stopped, once somebody has said who it is there.
-- name: RequeueForContact :exec
UPDATE book_invoices b SET state = 'waiting', problem = '', remedy = '', next_at = $3 FROM invoices i
WHERE i.id = b.invoice_id AND b.book_id = $1 AND i.client_id = $2 AND b.state = 'stopped';

-- name: GetBookInvoice :one
SELECT * FROM book_invoices WHERE book_id = $1 AND invoice_id = $2;

-- name: LockBookInvoice :one
SELECT * FROM book_invoices WHERE book_id = $1 AND invoice_id = $2 FOR UPDATE;

-- name: LookForVoided :exec
UPDATE book_invoices SET state = 'sending', problem = '', remedy = '', next_at = $2
WHERE invoice_id = $1 AND state IN ('waiting', 'stopped') AND asked_at IS NOT NULL;

-- name: DropBookInvoice :exec
DELETE FROM book_invoices WHERE invoice_id = $1 AND state IN ('waiting', 'stopped');

-- name: ClaimBookInvoice :one
UPDATE book_invoices SET attempts = attempts + 1, next_at = sqlc.arg(until)::timestamptz
WHERE (book_id, invoice_id) = (
    SELECT b.book_id, b.invoice_id FROM book_invoices b
    WHERE b.book_id = $1 AND b.state IN ('waiting', 'sending') AND b.next_at <= sqlc.arg(now)::timestamptz
    ORDER BY b.next_at, b.invoice_id LIMIT 1 FOR UPDATE SKIP LOCKED
) RETURNING *;

-- "Attempts" says that nobody else has taken it over since it was claimed.
-- name: MoveBookInvoice :execrows
UPDATE book_invoices SET state = $4, problem = $5, remedy = $6, next_at = $7, asked_at = $8, asked_contact = $9 WHERE book_id = $1 AND invoice_id = $2 AND attempts = $3;

-- name: BookInvoiceSent :execrows
UPDATE book_invoices SET state = 'sent', remote_id = $4, problem = '', remedy = '', seen = '', total_pence = $5, our_pence = $6 WHERE book_id = $1 AND invoice_id = $2 AND attempts = $3;

-- name: SeeBookInvoice :exec
UPDATE book_invoices SET seen = $3, total_pence = $4, paid_pence = $5, seen_at = $6 WHERE book_id = $1 AND invoice_id = $2;

-- Unpaid ones, those paid lately in case a payment is taken back, and any that
-- differ from what is here, such as those that were voided only here.
-- name: ListToCheck :many
SELECT b.invoice_id, b.remote_id::text AS remote_id FROM book_invoices b JOIN invoices i ON i.id = b.invoice_id
WHERE b.book_id = $1 AND b.state = 'sent' AND i.status IN ('issued', 'paid')
  AND (i.status = 'issued' OR b.seen <> 'paid' OR i.paid_on > sqlc.arg(since)::date)
  OR b.book_id = $1 AND b.state = 'sent' AND i.status = 'void' AND b.seen <> 'void'
ORDER BY b.invoice_id;

-- Those that are not there yet, and those that are not as they should be.
-- name: ListBookInvoices :many
SELECT sqlc.embed(b), i.number, i.buyer_name, i.status,
    EXISTS (SELECT 1 FROM hour_blocks h WHERE h.invoice_id = i.id) AS top_up
FROM book_invoices b JOIN invoices i ON i.id = b.invoice_id
WHERE b.book_id = $1 AND CASE WHEN i.status = 'void' THEN b.state = 'sent' AND b.seen <> 'void'
    ELSE b.state <> 'sent' OR b.seen = 'void' OR b.seen <> 'paid' AND b.total_pence <> b.our_pence END
ORDER BY i.number DESC;

-- Invoices that are owed and were never sent, as they were issued before.
-- name: ListNotInBook :many
SELECT i.id FROM invoices i
WHERE i.status = 'issued' AND NOT EXISTS (SELECT 1 FROM book_invoices b WHERE b.invoice_id = i.id AND b.book_id = $1);

-- An invoice in accounts that are no longer connected.
-- name: ListOldBooks :many
SELECT k.name, k.provider FROM book_invoices b JOIN books k ON k.id = b.book_id
WHERE b.invoice_id = $1 AND b.state IN ('sending', 'sent') AND b.seen <> 'void' AND b.book_id IS DISTINCT FROM (SELECT a.book_id FROM accounting a) ORDER BY k.id;

-- name: ListInvoiceTaxRates :many
SELECT DISTINCT i.tax_rate_bp FROM book_invoices b JOIN invoices i ON i.id = b.invoice_id WHERE b.book_id = $1 AND b.state = 'stopped' ORDER BY 1;

-- Reminders wait if payments could not be checked.
-- name: ReminderMustWait :one
SELECT EXISTS (
    SELECT 1 FROM book_invoices b JOIN accounting a ON a.book_id = b.book_id
    WHERE b.invoice_id = $1 AND b.state = 'sent' AND (a.checked_at IS NULL OR a.checked_at < sqlc.arg(before)::timestamptz)
);
