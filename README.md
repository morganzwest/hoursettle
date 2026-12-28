<img src="web/public/icon.svg" width="56" alt="">

# Hoursettle

[![CI](https://github.com/morganzwest/hoursettle/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/morganzwest/hoursettle/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/morganzwest/hoursettle)](https://github.com/morganzwest/hoursettle/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/morganzwest/hoursettle)](go.mod)
[![Licence](https://img.shields.io/github/license/morganzwest/hoursettle?label=licence)](LICENSE)

Time tracking and invoicing for consultancies whose clients pay for "10 hours a month, on average".

A quiet January offsets a busy February, and only the difference is billed. Hoursettle does that sum, shows how it got there, and drafts the invoice. You host it yourself.

![Month end: a chart of three months of hours settling to 2 hours over, beside the invoice it produces](docs/month-end.png)

## Try it

You need Docker Engine 27 or later, or a current Docker Desktop.

```sh
git clone https://github.com/morganzwest/hoursettle.git
cd hoursettle
docker compose -f compose.demo.yaml up --build
```

Open <http://localhost:8080> and sign in as `priya@example.com` with the password `hoursettle-demo`. Go to **Month end**, close Harbour's month and issue the invoice.

To see what a client sees, open <http://localhost:8080/portal> in a private window and sign in as `rhea@example.com` with the same password.

The demo sends no real email and takes no real payments. To remove it, run `docker compose -f compose.demo.yaml down`.

## Install it

1. In the cloned folder, copy `.env.example` to `.env`. Set `POSTGRES_PASSWORD` and `HOURSETTLE_SECRET_KEY`, as the file explains.
2. Run `docker compose up -d --wait`.
3. Open <http://localhost:8080> and create your account. The first account is the admin.

[Running Hoursettle](docs/RUNNING.md) covers HTTPS, email, backups and updates.

## Use it

1. **Add a client**, then add an agreement to it: the monthly fee, the hours, and how many months to average over.
2. **Add a project** under that agreement, and choose who can log time to it.
3. **Log time** each week, by hand, or with the live timer if you turn it on.
4. **Close the month** when it ends. Month end shows the hours, the sum and the invoice before you agree to anything.
5. **Issue the invoice**, then download it as a PDF or email it.

## How averaging works

Harbour pays for 10 hours a month.

| | Jan | Feb | Mar | Quarter |
|---|---|---|---|---|
| Used | 9 | 15 | 8 | 32 |
| Allowed | 10 | 10 | 10 | 30 |
| Difference | -1 | +5 | -2 | **+2** |

Averaged over the quarter, Harbour pays for 2 extra hours. Billed month by month, it would be 5.

You can average over 1 to 12 months, and unused hours can expire or carry forward. [All the rules](docs/SCOPE.md#agreements).

## What else it does

- **Other agreements:** pay as you go, fixed monthly fees, fixed-price projects and [prepaid hours](docs/features/agreements.md)
- **[Forecasts and alerts](docs/features/agreements.md)** before a client goes over
- **[Client portal](docs/SCOPE.md#client-portal)** under your logo, where you choose what each client sees
- **[Extra hours agreed first, online payment and profit](docs/features/clients-and-money.md)**
- **[Weekly approval, a live timer and calendar suggestions](docs/features/time.md)**
- **[Reports](docs/SCOPE.md#reports-and-exports)**, with export to Excel
- **[Xero, QuickBooks Online, CSV import](docs/features/connections.md)**, and an [API with webhooks](docs/API.md)
- **[Passkeys, authenticator codes, SSO and SCIM](docs/SIGN_IN.md)**

![The client portal: hours left this period, invoices, and time for the month](docs/portal.png)

Each installation serves one company, and works in pounds only. See [what it leaves out](docs/SCOPE.md#not-included).

## Develop it

Hoursettle is a Go API, a Vue app and Postgres. [Developing Hoursettle](docs/DEVELOPING.md) covers setup, tests and where things are.

## Licence

[MIT](LICENSE)
