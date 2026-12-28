# Hoursettle: scope

28 December 2026. Every stage in the [build order](#build-order) is built. Stages 0 to 4 were v1. Stages 5 to 8 add teams, more ways to sign in and a new interface.

## What it is

Hoursettle tracks consultants' time against what each client has agreed to pay for, then works out what to invoice.

Plenty of tools track time. The part worth building is the agreement: "Harbour gets 10 hours a month, averaged over the quarter, and pays for anything over." Most small firms work that out by hand in a spreadsheet. v1 is finished when Hoursettle does it correctly and can show the client how it got there.

**v1 is done when** a stranger can clone the repo, start it with one command, and take a sample averaged-hours client through a full quarter to a correct invoice.

## Agreements

An agreement belongs to a client and covers one or more projects. A client can have several.

### One formula

At the end of each settlement window:

```
balance = hours used - hours allowed - unused hours carried in

balance > 0   bill the balance at the overage rate, then reset to zero
balance < 0   the unused hours expire or carry forward, as the agreement says
```

### Worked example: Harbour, 10 hours a month

| | Jan | Feb | Mar | Quarter |
|---|---|---|---|---|
| Used | 9 | 15 | 8 | 32 |
| Allowed | 10 | 10 | 10 | 30 |
| Variance | -1 | +5 | -2 | **+2** |

The same hours give three different bills, depending on two settings:

| Window | Unused hours | Billed | When |
|---|---|---|---|
| 1 month | Expire | 5 hours | February |
| 1 month | Carry forward | 4 hours | February, with 2 hours carried into April |
| 3 months | Expire | 2 hours | End of March |

The third row is "billed on average". Both are set on each agreement:

- **Window:** any whole number of months from 1 to 12. New averaged agreements start at 3.
- **Unused hours:** expire, carry forward up to a cap, or carry forward without a cap. New agreements start at expire.

### Types

Every type except a fixed-price project is a preset over the same settings, so there is one calculation to build and test. A fixed-price project has no monthly sum to work out: its fee is invoiced once.

| Type | Fee | Hours allowed | Window | Overage | Unused hours |
|---|---|---|---|---|---|
| Pay as you go | None | 0 | 1 month | Billed | n/a |
| Fixed retainer | Monthly | No limit | n/a | n/a | n/a |
| Monthly hours | Monthly | e.g. 10 | 1 month | Billed or absorbed | Expire |
| Monthly hours with rollover | Monthly | e.g. 10 | 1 month | Billed or absorbed | Carry, cap optional |
| **Averaged hours** | Monthly | e.g. 10 | 2 to 12 months | Billed or absorbed | Expire or carry, cap optional |
| Fixed-price project | One-off | Estimate only | n/a | Warning only | n/a |

### Rules

- **Windows are fixed blocks counted from the agreement's first month, not rolling.** In a rolling average, one busy month falls inside several windows and could be billed more than once.
- **The monthly fee is invoiced every month.** Only the overage waits for the end of the window.
- **Changes to terms have a start date.** Moving Harbour to 15 hours from April does not alter January to March.
- **A window's allowance is the sum of its months**, so a change partway through still works.
- **Part months are pro-rated by day**, and a manager can override the figure.
- **Overage is charged at the rate in force on the window's last day.**
- **The window and unused-hours settings last for the whole agreement.** Changing them means starting a new agreement.
- **Ending an agreement early settles it on the end date.** Unused hours expire, as there is no next window.
- **Closing a month locks its time entries.** Time added late counts in the next open month and is labelled with its real date. Issued invoices never change.
- **Only billable time counts** towards the allowance.
- Time is stored in whole minutes and money in whole pence.

### Test cases for the calculation

All use 10 hours a month, a 3-month window, and unused hours expiring, unless stated.

| Case | Hours used | Expected |
|---|---|---|
| Over on average | 9, 15, 8 | Bill 2 |
| Exactly on average | 9, 15, 6 | Bill 0 |
| Under on average | 9, 15, 4 | Bill 0, 2 hours expire |
| Under, unused hours carry | 9, 15, 4 | Bill 0, 2 hours carry into the next window |
| Under, carry capped at 1 hour | 9, 15, 4 | Bill 0, 1 hour carries, 1 expires |
| 1-month window, carry | 9, 15, 8 | Bill 4 in Feb, 2 hours carry into April |
| 1-month window, expire | 9, 15, 8 | Bill 5 in Feb |
| Allowance rises to 15 from Feb | 9, 15, 8 | Allowed 40, bill 0 |
| Agreement ends 28 Feb | 9, 15 | Bill 4 |
| 1 hour for Feb added after March closes | 9, 15, 8 | Q1 still bills 2, the hour counts in April |
| Starts 16 Jan | n/a | January allows 310 minutes (16 of 31 days) |

## Roles and views

What someone can reach depends on two things: their **role**, and the **teams** they are on. Consultants and employees have the same access, so both are members. The first account created is an admin.

### Scopes

Every route in the API needs exactly one scope. A test tries each of them as each kind of person.

| Scope | Covers | Who has it |
|---|---|---|
| Work | Own time, assigned projects, own account | Everyone |
| Clients | Dashboards, clients and teams, limited to the clients of their own teams | Anyone on a team, managers, admins |
| Billing | Every client, agreements, projects, teams, month end, invoices | Managers, admins |
| Admin | People, roles, company details, authentication | Admins |

### Teams

- A team is either **sales** or **customer success**, and has members and leads.
- A client can be given to several teams. On each team, one person can look after it.
- Members see the team's dashboard and its clients: hours, projects, retainers, latest work and what needs attention.
- Each team either sees money or does not. If it does, its members can open the agreements and invoices of its clients, but not change them.
- A lead chooses who on the team looks after each client. Only a manager can give a client to a team or take it away.

A client needs attention when it is over its hours, has used 85% of them, has an agreement ending within 60 days, has had no work for 30 days, or has no agreement.

### Clients, retainers and projects

A client can have any number of retainers and projects. A project either counts towards one of the client's retainers, has its own fixed price, or is not billed.

### By role

| | Member (consultant or employee) | Manager |
|---|---|---|
| **Home screen** | My week, plus hours left on my projects. On a team, its dashboard | Dashboard of every client, with what is waiting to be closed |
| Time entries | Own | Everyone's |
| Clients and projects | Assigned projects and their clients, and their teams' clients | All |
| Hours used, left and balance | On assigned projects and their teams' clients | Yes |
| Fees, rates and invoices | Only for clients of a team that sees money | Yes |
| Create or change agreements | No | Yes |
| Close months, waive overage | No | Yes |
| Invite people, set roles, authentication | No | Admins only |

The API enforces these rules, and it leaves money fields out of responses for anyone who may not see them. Hiding them on screen is not enough.

## Signing in

Everything here is set on the Authentication page, and everything but passwords is optional. [Setting it up](SIGN_IN.md) has the steps.

| Way in | Rules |
|---|---|
| Password | On by default. Can be turned off once an admin has signed in with SSO. |
| Passkeys | On by default. They need no code as well. |
| Authenticator codes | Off, optional or required after a password. Set up with a QR code, with ten recovery codes. |
| OpenID Connect | Limited to the company's email domains. |
| SAML 2.0 | The same limits. People start from the Hoursettle sign-in page. |
| SCIM 2.0 | Adds, updates and deactivates people. A group can be linked to a team and then decides its members. |

- Changes to how someone signs in need a sign-in from the last 15 minutes.
- Authenticator secrets and the OpenID Connect secret are encrypted. Tokens, links and recovery codes are stored only as hashes.
- An admin who is locked out can be let back in with a command on the server.

## Month end and invoicing

1. When a month ends, each agreement appears in the manager's review list with its hours, variance and running balance.
2. The manager corrects any entries and closes the month.
3. While closing, the manager can waive some or all of the overage, with a reason that is kept private.
4. Hoursettle drafts an invoice for that agreement and month, with the monthly fee and, at the end of a window, any overage.
5. The invoice includes the month-by-month variance table, so the client can see why they are being charged.
6. The manager issues it, which gives it the next number and fixes its contents, then prints it or saves it as a PDF from the browser, sends it, and later marks it paid.

A mistake can be undone. The latest closed month of an agreement can be reopened, which discards its draft. If the invoice was already issued, it has to be voided first, and its number is never used again.

Nothing goes to a client automatically. Invoices carry one optional tax rate, so VAT works without being required.

## Architecture

Anyone should be able to run this without signing up for a service, so Hoursettle needs only Postgres.

| Part | Choice | Why |
|---|---|---|
| API | Go with chi | chi is small and uses Go's standard HTTP types. |
| Database | Postgres, with sqlc and pgx | Plain SQL in, typed Go out, with no ORM. |
| Migrations | goose | The schema lives in the repo. |
| Login | Passwords, passkeys, codes, OpenID Connect, SAML and SCIM, with sessions stored in Postgres | No outside service needed. Maintained libraries do the hashing, sessions and protocols. |
| Invites and resets | A manager creates a link and shares it | Works without an email server. |
| Frontend | Vue 3, Tailwind, shadcn-vue and Vite | Built to static files that the Go program serves. The components live in the repo, and no dropdown or date picker is left to the browser. |
| Running it | Docker Compose: Postgres and one Go program that also serves the Vue app | One command to try it. |

```
cmd/hoursettle/       starts the server
internal/billing/     the calculation: no database, no HTTP
internal/app/         the rules: closing months, invoices, access, signing in
internal/store/       SQL queries and the Go generated from them
internal/httpapi/     routes, sessions, access checks, SCIM
internal/demo/        sample data
migrations/
web/                  the Vue app
compose.yaml          real use
compose.demo.yaml     sample data, nothing kept
```

`internal/billing` depends on nothing else, so the test cases above run without a database.

### Main tables

- `settings` (company details, tax, payment terms)
- `users` (role), `sessions`, `links` (invites and password resets)
- `teams`, `team_members`, `client_teams` (which team has a client, and who looks after it)
- `auth_settings`, `passkeys`, `authenticators`, `recovery_codes`, `identities` (SSO), `scim_groups`
- `clients`, `projects`, `project_members`
- `agreements`, `agreement_terms` (one row per change, with a start date), `allowance_overrides`
- `time_entries`
- `periods` (one per closed month of an agreement: fee, allowed, used, balance)
- `settlements` (one per window: balance, billed, waived, reason)
- `invoices`, `invoice_lines`

Each installation serves one company, so there is no `accounts` table.

## Build order

| Stage | Delivers | Finished when |
|---|---|---|
| 0. New repo | Public repo, licence, automated tests, Go skeleton | A push runs the tests |
| 1. Calculation | `internal/billing` with tests | Every test case above passes |
| 2. Core records | Postgres, login, clients, agreements, projects and time, with role checks | Time logged for Harbour moves the balance |
| 3. Month end | Review, close, settle, draft invoice | A full quarter produces the right invoice |
| 4. Finish | Both home screens, sample data, Docker Compose, README | Someone else can run it from the README alone |
| 5. Access | Scopes, admins, teams, clients given to people | Every route is tested against every kind of person |
| 6. Signing in | Passkeys, codes, OpenID Connect, SAML, SCIM | Each works end to end in a test, and is set up from one page |
| 7. Interface | Every screen rebuilt on shadcn-vue, light and dark | No control is left to the browser's own dropdowns |
| 8. Dashboards | One for each team, and one for every client | Sales and customer success can see what needs attention |

## Not included

| Left out | Why |
|---|---|
| Subscriptions, public signup, several companies per installation | It is not being sold as a service |
| Xero or QuickBooks sync | A good first request for contributors |
| Prepaid blocks of hours | Has no monthly cycle, so it needs its own rules |
| Different rates per person | There is one rate per agreement |
| Expenses | A separate workflow with receipts and approvals |
| Live timer, client login, emailed invoices, online payment | Convenience, not needed to bill correctly |
| Cost and profit reports | Needs salary data and tighter access rules |
| Several currencies | GBP only |
