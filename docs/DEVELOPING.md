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

## Update dependencies

[Dependabot](../.github/dependabot.yml) opens pull requests once a week for Go and npm packages, GitHub Actions, the base images in the `Dockerfile` and the images in the Compose files. Actions are pinned to a commit and base images to a digest, so that the same commit always builds from the same ones.

Dependabot does not cover these, so check them by hand:

- The version of `govulncheck` in [ci.yml](../.github/workflows/ci.yml). It still fetches the latest vulnerability data each time it runs.
- A new Debian version of the image that Hoursettle runs in, because `static-debian13` is part of that image's name.
- A new major version of Postgres, because existing data has to be moved to it first.

## Release a version

Push a tag such as `v1.2.0`. [The release workflow](../.github/workflows/release.yml) runs the CI checks on that commit, publishes the image as `1.2.0` and starts it. If all of that works, it moves `1.2` and `latest` to the same image.

- A tag never moves back. After `1.2.0`, releasing `1.1.1` moves `1.1` but not `latest`.
- A pre-release, such as `v1.3.0-rc.1`, is published only under its exact version.
- If a run fails, `latest` stays at a version that works. If only the last job failed, choose **Re-run failed jobs**, which uses the image that was already checked. Running all the jobs again builds a new image under the same version.
- GitHub uses the workflows in the tagged commit. Those in `v1.0.0` move `latest` every time, so before tagging a fix made from it, bring over `release.yml` and `ci.yml` from `main`.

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
