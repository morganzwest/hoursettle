# Hoursettle: scope

28 December 2026. Every stage in the [build order](#build-order) is built. Stages 0 to 4 were v1. Stages 5 to 8 were v2: teams, more ways to sign in and a new interface. Stages 9 to 11 were v3: what a business needs from day to day, a client portal, and reports. Stages 12 onwards are v4.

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

Every type with a monthly cycle is a preset over the same settings, so there is one calculation to build and test. Two have no monthly sum to work out: a fixed-price project is invoiced once, and prepaid hours when they are bought.

| Type | Fee | Hours allowed | Window | Overage | Unused hours |
|---|---|---|---|---|---|
| Pay as you go | None | 0 | 1 month | Billed | n/a |
| Fixed retainer | Monthly | No limit | n/a | n/a | n/a |
| Monthly hours | Monthly | e.g. 10 | 1 month | Billed or absorbed | Expire |
| Monthly hours with rollover | Monthly | e.g. 10 | 1 month | Billed or absorbed | Carry, cap optional |
| **Averaged hours** | Monthly | e.g. 10 | 2 to 12 months | Billed or absorbed | Expire or carry, cap optional |
| Fixed-price project | One-off | Estimate only | n/a | Warning only | n/a |
| Prepaid hours | For each top-up | What was bought | n/a | Comes off the next top-up | Last until used, or for 3 to 24 months |

### Rules

- **Windows are fixed blocks counted from the agreement's first month, not rolling.** In a rolling average, one busy month falls inside several windows and could be billed more than once.
- **The monthly fee is invoiced every month.** Only the overage waits for the end of the window.
- **Changes to terms have a start date.** Moving Harbour to 15 hours from April does not alter January to March. New terms last until the next ones that are already set. The form starts from the figures in force on the date chosen, and says when others take over.
- **A window's allowance is the sum of its months**, so a change partway through still works.
- **Part months are pro-rated by day**, and a manager can override the figure.
- **Overage is charged at the rate in force on the window's last day**, or at the rate a client agreed to for extra hours, if that is lower.
- **Agreed extra hours do not add to the allowance.** They only fix the price of hours that turn out to be over. [How that works](features/clients-and-money.md#what-an-agreed-request-does-to-the-bill).
- **The window and unused-hours settings last for the whole agreement.** Changing them means starting a new agreement.
- **Ending an agreement early settles it on the end date.** Unused hours expire, as there is no next window.
- **Closing a month locks its time entries.** Time added late counts in the next open month and is labelled with its real date. Issued invoices never change.
- **Only billable time counts** towards the allowance.
- Time is stored in whole minutes and money in whole pence.
- **A typed figure that could mean two things is refused, with a message that says how to write it.** For hours, 1,5 is 1.5, but 1,250 could be 1250 or 1.25. For money, commas and spaces only separate thousands, so 12,50 is refused. A dot is always a decimal point.

### Looking ahead

[What it does, rule by rule](features/agreements.md).

- A forecast says where a period will end at the pace so far, or says that it is too early to tell. It is worked out by the month-end calculation, with the days to come filled in.
- Finished months can be replayed under other terms, to show what the client would have paid. Both sides come from the month-end calculation too.
- Alerts go out at 75%, 90% and 100% of an agreement's hours: to whoever looks after the client, and to the client if an admin turns that on. Each goes once in a period.
- Clients never see a forecast, and nobody without access to money sees a price in any of these.

### Prepaid hours

- A client buys a block of hours, which drafts an invoice, and time uses it up. Topping up adds another.
- Hours that expire first are used first, by the date of the work.
- When they run out, time can still be logged. The agreement shows how far over it is, and the next top-up pays that off.
- Voiding a top-up's invoice takes its hours back.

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
| Billing | Every client, agreements, projects, teams, month end, invoices, reports and import | Managers, admins |
| Admin | People, roles, company details, time settings, email, the client portal, online payment, connections, costs and profit, authentication, activity | Admins |
| Portal | One client's own time and invoices, as far as the portal's settings allow. Answering requests for extra hours, and paying | That client's contacts, who have no other access |

### Teams

- A team is either **sales** or **customer success**, and has members and leads.
- A client can be given to several teams. On each team, one person can look after it.
- Members see the team's dashboard and its clients: hours, projects, agreements, latest work and what needs attention.
- Each team either sees money or does not. If it does, its members can open the agreements and invoices of its clients, but not change them.
- A lead chooses who on the team looks after each client. Only a manager can give a client to a team or take it away.

A client needs attention when it is over its hours, is heading over them, has used 85% of them, has an agreement or prepaid hours ending within 60 days, has had no work for 30 days, or has no agreement.

### Clients, agreements and projects

A client can have any number of agreements and projects. A project either counts towards one of the client's agreements, has its own fixed price, or is not billed.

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
6. If the invoice would have no address or payment details on it, Hoursettle says so first.
7. The manager issues it, which gives it the next number and fixes its contents, then emails it or downloads it as a PDF, and later marks it paid.

A mistake can be undone. The latest closed month of an agreement can be reopened, which discards its draft. What was waived is offered again when it is closed. If the invoice was already issued, it has to be voided first, and its number is never used again.

Nothing goes to a client automatically unless an admin turns on late payment reminders or alerts about hours. Invoices carry one optional tax rate, so VAT works without being required.

Payment terms and a reference can be set for each client. An invoice past its due date is shown as late.

## Changing and combining invoices

[What it does, rule by rule](features/invoices.md).

- A draft can be given extra lines, discounts and a note. What came from an agreement cannot be edited, and an issued invoice never changes.
- Discounts come off before tax, and an invoice cannot go below zero.
- One invoice can cover several of a client's agreements, and shows how the hours of each were worked out. A client can be set to always get one invoice.
- Each month of an agreement is on one invoice at a time. Voiding an invoice releases every month on it, and it can be drafted again.
- A single invoice can be hidden from the client portal.

## Time

[What it does, rule by rule](features/time.md). Everything here is off until an admin turns it on.

- People submit each week from their board. A manager, or the lead of their team, approves it or sends it back with a reason. Changing an approved week sends it back for approval.
- Month end shows which weeks are not approved. The company chooses whether that is a warning or stops the month from closing.
- A company can expect some hours each week. Anybody below them gets one email on Friday afternoon.
- Each person has one timer, which makes a normal time entry when it stops.
- Meetings from a person's own calendar show on their week, to add in one click. Nobody else sees them, and they are not stored.

## Client portal

- Off by default. An admin turns it on for the company, and a manager for each client.
- The company's settings apply to every client, unless a client has its own.
- What can be shown: time (every entry, only totals, or none), descriptions, names, time that is not charged for, hours left, open months, invoices, and Excel downloads. Drafts, private reasons and other clients are never shown.
- The API leaves out what is not shared. Hiding it on screen is not enough.
- A contact belongs to one client. They are invited with a link, sign in with a password, and share nothing with staff accounts.
- Changing a setting or removing a contact takes effect at once.

## Reports and exports

- Three reports: time, agreements (hours, fees and earnings per hour) and invoices (invoiced, tax, paid, and what is unpaid by age).
- Time can be filtered by date, team, client, project, person, agreement and whether it is billable, and grouped two levels deep with months or weeks across the top.
- Saved reports keep every choice. A range such as last month moves on by itself.
- Excel files hold dates, hours and money as real values. Totals are formulas that follow the filters. CSV files are there too. In the CSV file of time, the Hours column is rounded to two decimals. The last column, Minutes, is exact and adds up to the total in the app.
- Agreements and invoices cannot be split by person or project, so those sheets cover each client in full.

## Email

[What it does, rule by rule](features/email.md).

- Off by default. An admin enters the company's own mail server, so nothing goes through anyone else.
- Mail waits in a queue in the database. A slow or broken server holds nobody up, and a restart loses nothing.
- Invoices go with a PDF. Invites and password links can be emailed or copied.
- A request for extra hours can be emailed to the client, and whoever asked gets the answer.
- Late payment reminders go out on up to three chosen days, counted from the due date, in office hours, and stop once an invoice is paid.
- Alerts about hours used go to staff as soon as email is set up, and to clients only if an admin turns that on. Staff can stop each one that is about to go to a client.

## Extra hours, online payment and profit

[What they do, rule by rule](features/clients-and-money.md).

- A manager can ask a client to agree to extra hours before they are billed. A contact answers in the portal, and the record of it cannot be changed. No answer ever alters an invoice.
- Clients can pay an invoice in the portal on Stripe's own page. It is off until an admin enters the company's own keys. Only a signed message from Stripe, or its answer to a question, marks an invoice as paid.
- Admins can set what an hour of each person's time costs, and see the profit on each client. Nobody else can see either.

## Connections

[What they do, rule by rule](features/connections.md). All are off until somebody uses them.

- **Import:** clients, projects and past time from CSV files. A preview shows what would happen. Then everything in the file is saved, or nothing. Importing a file twice adds nothing, and time never lands in a closed month.
- **API keys:** each has a name, chosen permissions and an optional last day. A key that may not see money never receives an amount. [How to use the API](API.md).
- **Webhooks:** signed messages that say what happened and to which record, and nothing else. They only go to public addresses.
- **Xero and QuickBooks Online:** issued invoices are sent, and payments come back. An invoice is never created twice there, however a request ends. Each company uses an app of its own.

## Activity

Admins can see who changed what, and when: sign-ins, access, clients, agreements and billing. It cannot be edited.

## Architecture

Anyone should be able to run this without signing up for a service, so Hoursettle needs only Postgres.

| Part | Choice | Why |
|---|---|---|
| API | Go with chi | chi is small and uses Go's standard HTTP types. |
| Database | Postgres, with sqlc and pgx | Plain SQL in, typed Go out, with no ORM. |
| Migrations | goose | The schema lives in the repo. |
| Login | Passwords, passkeys, codes, OpenID Connect, SAML and SCIM, with sessions stored in Postgres | No outside service needed. Maintained libraries do the hashing, sessions and protocols. |
| Invites and resets | A link, emailed or copied | Works without an email server. |
| Email | go-mail, through any SMTP server | Most companies already have one. |
| Calendars | golang-ical for the format, rrule-go for repeats | An iCal address works with Google and Outlook, and needs no app registered with either. A private address on the server's own network cannot be reached. |
| Invoices as PDFs | go-pdf | No browser needed on the server. |
| Frontend | Vue 3, Tailwind, shadcn-vue and Vite | Built to static files that the Go program serves. The components live in the repo, and no dropdown or date picker is left to the browser. |
| Online payment | Stripe Checkout, through its HTTP API | Card details stay with Stripe. It needs only a few calls, so there is no library for it. |
| Excel | excelize | Writes large files without holding them all in memory. |
| Running it | Docker Compose: Postgres and one Go program that also serves the Vue app, with Caddy for HTTPS if wanted | One command to try it. |

```
cmd/hoursettle/       starts the server
internal/billing/     the calculation: no database, no HTTP
internal/app/         the rules: closing months, invoices, access, signing in
internal/store/       SQL queries and the Go generated from them
internal/httpapi/     routes, sessions, access checks, SCIM, exports
internal/workbook/    writes Excel files
internal/invoicepdf/  writes invoices as PDFs
internal/mailer/      talks to the mail server
internal/stripe/      talks to Stripe
internal/fakestripe/  a pretend Stripe, for tests and the sample data
internal/calendar/    reads people's calendars
internal/csvfile/     reads CSV files as people save them
internal/books/       talks to Xero and QuickBooks
internal/outbound/    connects to public addresses only, for webhooks and calendars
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
- `hour_blocks` (one per top-up of prepaid hours), `hour_alerts` (each threshold passed, and whether it was sent)
- `time_settings`, `expected_hours`, `timesheets` (weeks submitted, approved or sent back), `timers`
- `calendars` (encrypted addresses), `meetings` (fingerprints of those added or ignored), `nudges`
- `periods` (one per closed month of an agreement: fee, allowed, used, balance)
- `settlements` (one per window: balance, billed, waived, reason)
- `invoices`, `invoice_parts` (the agreements and months on an invoice), `invoice_lines` (charges, added lines and discounts)
- `logo`, `portal_settings`, `client_portals` (a client's own settings), `contacts`
- `saved_reports`, `events` (the activity log)
- `email_settings`, `emails` (waiting and sent), `invoice_reminders`, `contact_resets` (password links that contacts asked for)
- `extra_requests` (extra hours that clients were asked for), `stripe_settings`, `payments`, `person_costs`
- `imports`, `api_keys`, `webhooks`, `webhook_messages`
- `accounting` (the connection), `books` (each set of accounts it has been to), `book_contacts`, `book_invoices` (where each invoice is on its way there)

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
| 9. Business use | Denser screens, activity log, late invoices, search, CSV files, HTTPS, backups | It can be installed, backed up and restored from the guide alone |
| 10. Client portal | Contacts, settings, logo, preview | A test shows that nothing switched off is ever sent |
| 11. Reports | Grouping, saved reports, Excel | Every formula in an exported file is worked out and checked by a test |
| 12. Email | Mail server, PDFs, invoices, links, late payment reminders | A test server that misbehaves loses nothing and sends nothing twice |
| 13. Invoices | Drafts that can be changed, one invoice for several agreements, hiding an invoice | The same total appears on screen, in the PDF, in the portal, by email and in Excel |
| 14. Agreements | Forecasts, alerts about hours, trying other terms, prepaid hours | Each forecast and replay matches what month end works out |
| 15. Time | Weekly approval, missing time emails, a live timer, calendar suggestions | Time that changes after it was approved always needs approving again |
| 16. Clients and money | Extra hours agreed in the portal, online payment, profit | A pretend Stripe that repeats, reorders and loses its messages never gets an invoice wrong |
| 17. Connections | Import, API keys, webhooks, Xero and QuickBooks | Every way a request can end leaves one invoice in the accounts |

## Not included

| Left out | Why |
|---|---|
| Subscriptions, public signup, several companies per installation | It is not being sold as a service |
| Part payments, and invoices that start in Xero or QuickBooks | An invoice is paid or it is not. The accounts can say more |
| Different rates per person | There is one rate per agreement |
| Expenses | A separate workflow with receipts and approvals |
| Credit notes | A wrong invoice is voided and issued again |
| Codes, passkeys or SSO for clients' contacts | They sign in with a password |
| Several currencies | GBP only |
