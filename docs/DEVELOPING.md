# Developing Hoursettle

## Set it up

You need Go (the version in [go.mod](../go.mod) or later), Node 24 and Docker.

```sh
docker run -d --name hoursettle-dev -p 127.0.0.1:5432:5432 \
  -e POSTGRES_USER=hoursettle -e POSTGRES_PASSWORD=dev postgres:18-alpine

export HOURSETTLE_DATABASE_URL=postgres://hoursettle:dev@localhost:5432/hoursettle
export HOURSETTLE_URL=http://localhost:5173    # the web app below, so passkeys work
export HOURSETTLE_SECRET_KEY=only-for-development-on-this-computer
go run ./cmd/hoursettle demo      # the API, with sample data

cd web && npm ci && npm run dev   # the web app, in a second terminal
```

## Run the tests

```sh
export HOURSETTLE_TEST_DATABASE_URL=$HOURSETTLE_DATABASE_URL
go test ./...                     # without that variable, database tests are skipped
cd web && npm run check && npm test
```

After changing `internal/store/queries.sql` or a migration, run [sqlc](https://sqlc.dev) 1.32 with `sqlc generate`.

## Where things are

| Folder | Holds |
|---|---|
| [`internal/billing`](../internal/billing) | The calculation, with no database or HTTP. [Its tests](../internal/billing/settle_test.go) are a good place to start. |
| [`internal/app`](../internal/app) | The rules: closing months, invoices, who sees what, signing in |
| [`internal/httpapi`](../internal/httpapi) | Routes, sessions, access checks, SCIM and exports |
| [`internal/workbook`](../internal/workbook) | Writes Excel files |
| [`internal/invoicepdf`](../internal/invoicepdf) | Writes invoices as PDFs |
| [`internal/mailer`](../internal/mailer) | Talks to the mail server |
| [`internal/csvfile`](../internal/csvfile) | Reads CSV files as people save them |
| [`internal/books`](../internal/books) | Talks to Xero and QuickBooks. [`internal/bookstest`](../internal/bookstest) stands in for them in tests, and to try things out. |
| [`internal/outbound`](../internal/outbound) | Connects to public addresses only, for webhooks |
| [`internal/store`](../internal/store) | SQL queries, and the Go that sqlc generates from them |
| [`migrations`](../migrations) | The database schema |
| [`web`](../web) | The Vue app, built into the Go program. Its components are [shadcn-vue](https://www.shadcn-vue.com). |
