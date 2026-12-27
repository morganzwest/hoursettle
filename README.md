# Hoursettle

Works out what a client owes when their agreement is "10 hours a month, on average".

Most time trackers can total up hours. Few can handle the agreements small consultancies actually sign, where a quiet January offsets a busy February and only the difference is billed. That usually ends up in a spreadsheet. Hoursettle does the sum, shows how it got there, and drafts the invoice.

![The month end screen: a chart of three months of hours settling to 2 hours over, beside the invoice it produces](docs/month-end.png)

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
| `priya@example.com` | Manager | Harbour's quarter has just finished. Close the month, then issue the invoice. |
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

- **Members** log time and see the hours left on their projects. The API never sends them fees, rates or invoices.
- **Managers** see everything. They set up clients and agreements, close months, waive overage and issue invoices.

## Use it for real

1. Copy `.env.example` to `.env` and set `POSTGRES_PASSWORD`.
2. Run `docker compose up --build -d`.
3. Open <http://localhost:8080> and create your account. **Do this before anyone else can reach the site**, because the first account created becomes the manager.
4. Put it behind a reverse proxy that provides HTTPS, then set `HOURSETTLE_HTTPS=true` in `.env` and run step 2 again.

Everything is stored in the `db` volume, so back that up. Invites and password resets are links you share yourself, so no email server is needed.

Each installation serves one company, in pounds. See [what v1 leaves out](docs/SCOPE.md#not-in-v1).

## Develop it

You need Go (the version in [go.mod](go.mod) or later), Node 24 and Docker.

```sh
docker run -d --name hoursettle-dev -p 127.0.0.1:5432:5432 \
  -e POSTGRES_USER=hoursettle -e POSTGRES_PASSWORD=dev postgres:18-alpine

export HOURSETTLE_DATABASE_URL=postgres://hoursettle:dev@localhost:5432/hoursettle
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
| [`internal/app`](internal/app) | The rules: closing months, invoices, accounts |
| [`internal/httpapi`](internal/httpapi) | Routes, sign-in and role checks |
| [`internal/store`](internal/store) | SQL queries, and the Go that sqlc generates from them |
| [`migrations`](migrations) | The database schema |
| [`web`](web) | The Vue app, built into the Go program |

## Licence

[MIT](LICENSE)
