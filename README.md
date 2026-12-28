# Hoursettle

Works out what a client owes when their agreement is "10 hours a month, on average".

Most time trackers can total up hours. Few can handle the agreements small consultancies actually sign, where a quiet January offsets a busy February and only the difference is billed. That usually ends up in a spreadsheet. Hoursettle does the sum, shows how it got there, and drafts the invoice.

![The month end screen: a chart of three months of hours settling to 2 hours over, beside the invoice it produces](docs/month-end.png)

Sales and customer success teams get their own dashboard of the clients they look after.

![A sales team's dashboard: hours worked and billed each month, and a list of clients with the hours left on each](docs/team.png)

Reports group hours any way you like, compare them with the period before, and export to Excel with working totals and charts.

![A report of hours by client and project for each month, with a chart above it](docs/reports.png)

Clients can have a portal under your own logo. You choose what each one sees: every entry or only totals, hours left, invoices, or none of it.

![The client portal: hours left this period, invoices, and time for the month](docs/portal.png)

## Try it

You need Docker Engine 27 or later, or a current Docker Desktop.

```sh
git clone https://github.com/morganzwest/hoursettle.git
cd hoursettle
docker compose -f compose.demo.yaml up --build
```

Open <http://localhost:8080> and sign in with the password `hoursettle-demo`.

| Email | Role | Try |
|---|---|---|
| `priya@example.com` | Admin | Harbour's quarter has just finished. Close the month, then issue the invoice. Then look at Profit. |
| `nadia@example.com` | Member, leads Sales | See the team's clients, and choose who looks after each one. |
| `maya@example.com` | Member, leads Customer Success | The same for a team that sees hours but no money. |
| `sam@example.com` | Member | Log some time and watch the hours left change. |

No email leaves your computer. Read what would have been sent, such as an invoice you issue, at <http://localhost:8025>.

For the client portal, open <http://localhost:8080/portal> in a private window. `rhea@example.com` sees every entry and invoice. `ana@example.com` sees only totals, and has extra hours to agree to. Payments there are pretend too: no card is needed, and Stripe is never contacted.

`docker compose -f compose.demo.yaml down` removes it all.

## How averaging works

Harbour pays for 10 hours a month.

| | Jan | Feb | Mar | Quarter |
|---|---|---|---|---|
| Used | 9 | 15 | 8 | 32 |
| Allowed | 10 | 10 | 10 | 30 |
| Difference | -1 | +5 | -2 | **+2** |

The same hours lead to different bills, depending on two settings in the agreement:

| Averaged over | Unused hours | Billed |
|---|---|---|
| 1 month | Expire | 5 hours |
| 1 month | Carry forward | 4 hours |
| 3 months | Expire | 2 hours |

Hours can be averaged over 1 to 12 months. Unused hours can expire, or carry forward with or without a cap. Pay as you go, fixed monthly fees and rollover hours are settings of the same calculation. Fixed-price projects are invoiced once. Prepaid hours are bought in blocks and used until they run out.

It also handles agreements that start or end partway through a month, terms that change partway through a period, and time logged after a month has been closed.

## Before the bill

- **Forecasts** say where a period is heading, such as "At this pace, about 6 hours over by the end of June". With too little to go on, they say that instead.
- **Alerts** go by email at 75%, 90% and 100% of an agreement's hours, to whoever looks after the client. The client can be told too, if you turn that on, and you can stop each email before it goes.
- **Other terms** can be tried on the months a client has already had, to show what they would have paid.

## Who sees what

| | Sees | Can change |
|---|---|---|
| **Member** | Their own time, their projects and the hours left on them | Their own time |
| **Member on a team** | Also the team's dashboard and clients, and their fees and invoices if the team is allowed to see money | A team's lead chooses who looks after each client, and approves the team's weeks |
| **Manager** | Every client, agreement and invoice | Clients, agreements, projects, teams, everyone's time and month end. Can import |
| **Admin** | Everything | Also people, roles, company details, time settings, email, the client portal, online payment, what people cost, profit, authentication and connections |
| **Client's contact** | In the portal only, what you have chosen to show their company | Their own password. They can agree to extra hours, and pay an invoice |

The API enforces this. It leaves money out of its answers for anyone who may not see it, and treats a client out of someone's reach as if it did not exist.

## Getting time logged and checked

Each part is off until an admin turns it on:

- **Weekly approval:** people submit their week, and a manager or team lead approves it or sends it back. Month end warns about weeks that are not approved, or waits for them.
- **Missing time:** one email on Friday to anybody below their expected hours.
- **Live timer:** start and stop it from any page.
- **Calendar suggestions:** people connect their own Google or Outlook calendar, and add meetings to their time in one click. Nobody else sees them.

## Client portal

Off until an admin turns it on, and then on only for the clients you choose. One set of choices covers every client, and any client can have its own:

- Time: every entry, only totals, or none
- Descriptions, names of your people, and time you do not charge for
- Hours left on their agreements
- Months that are still open, or only closed ones
- Invoices, and Excel downloads

A preview shows what a client sees. You add your logo, a colour and a welcome message.

## Invoices

- Add lines, discounts and a note to a draft before you issue it. After that, nothing on it changes.
- Put a client's agreements and projects on one invoice, each with its own hours worked out. Do it when you want, or every time for a client.
- Hide a single invoice from the client portal, for as long as you need.

## Extra hours, agreed first

When a client is about to go over, ask them to agree to more: how many hours, why, and what they cost. Anyone from the client who can use the portal agrees or declines there, and both sides keep a record of who answered and when. Agreed hours have their own line on the invoice, at the price that was agreed. They are charged only if the client is still over when the period ends.

## Online payment

Optional, through your own Stripe account. An unpaid invoice in the portal then has a **Pay** button, and marks itself as paid when Stripe says that the money has arrived. Card details never reach Hoursettle.

## Profit

For admins only. Set what an hour of each person's time costs you, and see what each client earned after that.

## Email

Optional, through your own mail server:

- Issue an invoice and email it with a PDF in one step.
- Send invites and password links, and let people who forget a password ask for a new link.
- Email a client a request for extra hours. Whoever asked gets the answer.
- Remind clients about late invoices on the days you choose. You can pause it for a client, stop it for one invoice, and check the list before each one goes.
- Tell your team, and clients if you like, when an agreement's hours are being used up.

Everything that was sent, or failed, is listed. Without email, invites and password links are ones you copy and share yourself.

## Connections

- **Import** clients, projects and past time from CSV files. You see what would happen before anything is saved, and time can be undone. For an agreement that is already running, say which month is the first to invoice here, and its earlier hours still count.
- **Xero and QuickBooks Online:** an invoice you issue appears there, and is marked as paid here once it is paid there. It never appears twice.
- **API keys and webhooks** let other programs ask questions, log time, and hear when an invoice is paid. Each key does only what you choose. [How to use them](docs/API.md).

## Reports and Excel

Reports cover time, agreements and invoices. Time can be grouped by client, project, person, agreement or date, two levels deep, with a column for each month or week. Reports can be saved and shared.

An Excel export has up to 13 kinds of sheet, from hours for each client to unpaid invoices by age, and a sheet for each client that is ready to send. You choose the sheets and columns. Dates, hours and money are real values, so the file is ready for more work.

## Signing in

An admin sets this up on the Authentication page. Everything but passwords is optional.

- **Passkeys:** a fingerprint, face or device PIN.
- **Authenticator codes:** six digits after a password, set up by scanning a QR code. Off, optional or required, with recovery codes.
- **SSO** through OpenID Connect, or **SAML 2.0**.
- **SCIM 2.0:** your identity provider adds and removes people, and its groups can decide who is on a team.

[How to set each one up](docs/SIGN_IN.md), and how to get back in if you are locked out.

## Use it for real

[Running Hoursettle](docs/RUNNING.md) covers installing it, HTTPS, backups and updates. An HTTPS server is included.

Each installation serves one company, in pounds. See [what it leaves out](docs/SCOPE.md#not-included).

## Develop it

You need Go (the version in [go.mod](go.mod) or later), Node 24 and Docker.

```sh
docker run -d --name hoursettle-dev -p 127.0.0.1:5432:5432 \
  -e POSTGRES_USER=hoursettle -e POSTGRES_PASSWORD=dev postgres:18-alpine

export HOURSETTLE_DATABASE_URL=postgres://hoursettle:dev@localhost:5432/hoursettle
export HOURSETTLE_URL=http://localhost:5173    # the web app below, so passkeys work
export HOURSETTLE_SECRET_KEY=only-for-development-on-this-computer
go run ./cmd/hoursettle demo      # the API, with sample data

cd web && npm ci && npm run dev   # the web app, in a second terminal
```

Run the tests:

```sh
export HOURSETTLE_TEST_DATABASE_URL=$HOURSETTLE_DATABASE_URL
go test ./...                     # without that variable, database tests are skipped
cd web && npm run check && npm test
```

After changing `internal/store/queries.sql` or a migration, run [sqlc](https://sqlc.dev) 1.32 with `sqlc generate`.

| Folder | Holds |
|---|---|
| [`internal/billing`](internal/billing) | The calculation, with no database or HTTP. [Its tests](internal/billing/settle_test.go) are a good place to start. |
| [`internal/app`](internal/app) | The rules: closing months, invoices, who sees what, signing in |
| [`internal/httpapi`](internal/httpapi) | Routes, sessions, access checks, SCIM and exports |
| [`internal/workbook`](internal/workbook) | Writes Excel files |
| [`internal/invoicepdf`](internal/invoicepdf) | Writes invoices as PDFs |
| [`internal/mailer`](internal/mailer) | Talks to the mail server |
| [`internal/csvfile`](internal/csvfile) | Reads CSV files as people save them |
| [`internal/books`](internal/books) | Talks to Xero and QuickBooks. [`internal/bookstest`](internal/bookstest) stands in for them in tests, and to try things out. |
| [`internal/outbound`](internal/outbound) | Connects to public addresses only, for webhooks |
| [`internal/store`](internal/store) | SQL queries, and the Go that sqlc generates from them |
| [`migrations`](migrations) | The database schema |
| [`web`](web) | The Vue app, built into the Go program. Its components are [shadcn-vue](https://www.shadcn-vue.com). |

## Licence

[MIT](LICENSE)
