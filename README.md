# Hoursettle

Works out what a client owes when their agreement is "10 hours a month, on average".

Most time trackers can total up hours. Few can handle the agreements small consultancies actually sign, where a quiet January offsets a busy February and only the difference is billed. That usually ends up in a spreadsheet. Hoursettle does the sum, shows how it got there, and drafts the invoice.

![The month end screen: a chart of three months of hours settling to 2 hours over, beside the invoice it produces](docs/month-end.png)

Sales and customer success teams get their own dashboard of the clients they look after.

![A sales team's dashboard: hours worked and billed each month, and a list of clients with the hours left on each](docs/team.png)

## Try it

You need Docker.

```sh
git clone https://github.com/morganzwest/hoursettle.git
cd hoursettle
docker compose -f compose.demo.yaml up --build
```

Open <http://localhost:8080> and sign in with the password `hoursettle-demo`.

| Email | Role | Try |
|---|---|---|
| `priya@example.com` | Admin | Harbour's quarter has just finished. Close the month, then issue the invoice. Then look at Authentication. |
| `nadia@example.com` | Member, leads Sales | See the team's clients, and choose who looks after each one. |
| `maya@example.com` | Member, leads Customer Success | The same for a team that sees hours but no money. |
| `sam@example.com` | Member | Log some time and watch the hours left change. |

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

Hours can be averaged over 1 to 12 months. Unused hours can expire, or carry forward with or without a cap. Pay as you go, fixed retainers and rollover hours are settings of the same calculation. Fixed-price projects are invoiced once.

It also handles agreements that start or end partway through a month, terms that change partway through a period, and time logged after a month has been closed.

## Who sees what

| | Sees | Can change |
|---|---|---|
| **Member** | Their own time, their projects and the hours left on them | Their own time |
| **Member on a team** | Also the team's dashboard and clients, and their fees and invoices if the team is allowed to see money | A team's lead chooses who looks after each client |
| **Manager** | Every client, agreement and invoice | Clients, agreements, projects, teams, everyone's time and month end |
| **Admin** | Everything | Also people, roles, company details and authentication |

The API enforces this. It leaves money out of its answers for anyone who may not see it, and treats a client out of someone's reach as if it did not exist.

## Signing in

An admin sets this up on the Authentication page. Everything but passwords is optional.

- **Passkeys:** a fingerprint, face or device PIN.
- **Authenticator codes:** six digits after a password, set up by scanning a QR code. Off, optional or required, with recovery codes.
- **SSO** through OpenID Connect, or **SAML 2.0**.
- **SCIM 2.0:** your identity provider adds and removes people, and its groups can decide who is on a team.

[How to set each one up](docs/SIGN_IN.md), and how to get back in if you are locked out.

## Use it for real

1. Copy `.env.example` to `.env` and set `POSTGRES_PASSWORD`.
2. Run `docker compose up --build -d`.
3. Open <http://localhost:8080> and create your account. **Do this before anyone else can reach the site**, because the first account created becomes an admin.
4. Put it behind a reverse proxy that provides HTTPS, then set `HOURSETTLE_URL` in `.env` to its `https://` address and run step 2 again.
5. For authenticator codes or OpenID Connect, also set `HOURSETTLE_SECRET_KEY`. [.env.example](.env.example) says how.

Everything is stored in the `db` volume, so back that up, and keep a copy of `.env`. Invites and password resets are links you share yourself, so no email server is needed.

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
| [`internal/httpapi`](internal/httpapi) | Routes, sessions, access checks and SCIM |
| [`internal/store`](internal/store) | SQL queries, and the Go that sqlc generates from them |
| [`migrations`](migrations) | The database schema |
| [`web`](web) | The Vue app, built into the Go program. Its components are [shadcn-vue](https://www.shadcn-vue.com). |

## Licence

[MIT](LICENSE)
