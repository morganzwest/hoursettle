# Running Hoursettle

You need a computer that stays on, with Docker Engine 27 or later (`docker version` shows it) or a current Docker Desktop. For use outside that computer, you also need a domain name.

## Install it

1. Clone the repository, or download it from the [latest release](https://github.com/morganzwest/hoursettle/releases/latest). Copy `.env.example` to `.env`. Set `POSTGRES_PASSWORD` and `HOURSETTLE_SECRET_KEY`, which the file explains how to make.
2. Run `docker compose up -d --wait`. This downloads the published image, for Intel and Arm. Add `--build` to build it yourself instead.
3. Open <http://localhost:8080> and create your account. The first account becomes an admin, so **do this before anyone else can reach the site**.

At this point only that computer can open it.

## Put it on the internet

Pick one. Both need `HOURSETTLE_URL=https://your-domain` in `.env`.

**With the HTTPS server included.** Point your domain at the computer, let ports 80 and 443 through its firewall, and add these to `.env`:

```sh
HOURSETTLE_PROXY=true
COMPOSE_PROFILES=https
```

It gets a certificate from Let's Encrypt and keeps it up to date.

**With a proxy of your own.** Send requests to `http://127.0.0.1:8080`, and add only `HOURSETTLE_PROXY=true`. The proxy has to add the visitor's address to `X-Forwarded-For`, as most do. Do not turn this on without a proxy: the limits on sign-in attempts would trust an address that anyone can make up.

Then run `docker compose up -d --wait` again.

## Settings

| In `.env` | What it does |
|---|---|
| `POSTGRES_PASSWORD` | The database's password. It is fixed the first time the database starts. |
| `HOURSETTLE_SECRET_KEY` | Encrypts the secrets behind authenticator codes, OpenID Connect, email, online payment, people's calendars, Xero, QuickBooks and webhooks. If it is lost or changed, they all have to be set up again. |
| `HOURSETTLE_URL` | The address people open. Passkeys and SSO work only there, and passkeys need a name, not a number. Links in email lead there. |
| `HOURSETTLE_EMAIL` | `off` stops all email, whatever is set inside Hoursettle. |
| `HOURSETTLE_CONNECTIONS` | `off` stops webhooks, Xero, QuickBooks and Stripe, whatever is set inside Hoursettle. |
| `HOURSETTLE_PROXY` | `true` if every request comes through a proxy. |
| `COMPOSE_PROFILES` | `https` starts the HTTPS server included. |
| `TZ` | Decides when a day, and so a month, ends. |
| `HOURSETTLE_VERSION` | Stay on one version, such as `1.0.0`, or `1.0` for its fixes only. Without it, `docker compose pull` gets the latest. |

Everything else is set inside Hoursettle.

## Send email

Email is optional. It needs `HOURSETTLE_SECRET_KEY`, and `HOURSETTLE_URL` set to the address people use.

1. Get the SMTP details from whoever provides your email: a server, a port, a username and a password. Google and Microsoft may want an app password, or an administrator to allow it. A relay such as Amazon SES or Postmark works too.
2. In Hoursettle, open **Settings**, **Email**, fill them in and choose **Send a test**.
3. Turn on **Send email** and save.

Use a from address that your mail server is allowed to send for. Messages are much less likely to land in junk if the domain has SPF and DKIM records for that server.

Late payment reminders are off until you turn them on, on the same page. So are emails to clients about hours used. Your team gets those as soon as email is on, unless you turn them off. A client whose portal is set to hide hours is sent none, because the email would show them.

## Take payments online

Optional. Clients pay an invoice from the client portal, on a page that your own Stripe account shows them. It needs `HOURSETTLE_SECRET_KEY`, and `HOURSETTLE_URL` set to an HTTPS address that Stripe can reach from the internet.

1. In Hoursettle, open **Settings**, **Online payment**. It shows the address and the events that Stripe needs.
2. In Stripe, make a restricted key with **Write** for **Checkout Sessions** and nothing else.
3. In Stripe, add a webhook endpoint with that address and those events. Copy its signing secret.
4. Paste both into Hoursettle, turn on **Take payments online** and save. This checks the key. The page then says when a message last came from Stripe, which shows that the webhook works.

To try it first, do the same in Stripe's test mode. A test key only tries the connection, and clients see nothing. The webhook has a different signing secret in live mode.

You choose the ways to pay in Stripe's own settings, and make refunds there. After refunding an invoice, mark it as unpaid in Hoursettle, and void it if it is no longer owed.

## Calendars

If you turn on calendar suggestions, the server fetches each person's calendar from Google, Microsoft or wherever it is. It needs `HOURSETTLE_SECRET_KEY`, and has to reach public addresses over HTTPS (port 443) directly, as it does not use a proxy. It refuses addresses on private networks.

## Connect Xero or QuickBooks

Optional. Hoursettle sends each invoice when you issue it, and marks it as paid when it is paid there. It needs `HOURSETTLE_SECRET_KEY`, and `HOURSETTLE_URL` starting with `https://`.

You make an app of your own, so that nobody else stands between Hoursettle and your accounts.

1. In Hoursettle, open **Settings**, **Connections**, choose Xero or QuickBooks, and copy the redirect address.
2. For Xero, sign in at [developer.xero.com](https://developer.xero.com/app/manage) and add a **web app**. For QuickBooks, sign in at [developer.intuit.com](https://developer.intuit.com) and add an app for **accounting**. Paste in the redirect address, for QuickBooks among the **production** settings of the app. Intuit asks some questions about the app before it gives you production keys. The development keys only work with a sandbox.
3. Copy the app's client ID and secret into Hoursettle, and choose **Sign in**. Pick the company whose accounts to use.
4. Choose where sales go and which tax rate to use. Nothing is sent before that.

The accounts have to be in pounds. QuickBooks has to be for a company outside the United States, with **custom transaction numbers** turned on under Sales in its settings.

Invoices keep their Hoursettle numbers. If the accounts already have some of the next ones, the page says so. Set a higher next number under **Settings**, **Company** first.

Other programs can use the [API and webhooks](API.md).

## Back it up

Everything is in the database, including the logo. This writes it to one file, and people can carry on working meanwhile:

```sh
docker compose exec -T db pg_dump -U hoursettle -Fc hoursettle > hoursettle.dump
```

Run it every day from a scheduler, and keep copies on another computer. Keep a copy of `.env` too, somewhere safe. The backup holds clients' details, invoices and what people cost, so treat it as confidential.

## Restore it

This **replaces everything** in Hoursettle with the backup.

**If Hoursettle sends email, put `HOURSETTLE_EMAIL=off` in `.env` first.** The backup does not know about payments marked or email sent since, so clients who have paid could be chased, and email that was waiting could go twice. After restoring, bring payments up to date, then remove the line and run `docker compose up -d` again. What was waiting is dropped, reminders due while it was off are left out, and none goes until the day after. For a copy that you only want to try something on, keep `HOURSETTLE_EMAIL=off`.

**If it uses Xero, QuickBooks, webhooks or online payment, add `HOURSETTLE_CONNECTIONS=off` too.** The backup does not know which invoices were sent since. After restoring, look for invoices in the accounts with numbers from after the backup, and set a higher next number under **Company**. Then remove the line and run `docker compose up -d` again. An invoice that is in the accounts already is found by its number, not sent twice. If Xero or QuickBooks says it is signed out, connect it again. For a copy, always keep it `off`: a copy that connects signs out the original.

**Payments made online since the backup are not in it either**, so clients could pay twice. Before removing the line, look in Stripe for them and mark those invoices as paid by hand. A copy that is not `off` could close payment pages that clients have open.

**A backup also brings back access that has been taken away since:** people and portal contacts who were removed, old roles and passwords, API keys, webhooks and the SCIM token, and the passkeys and codes of anyone who lost a device. The `signout` line below ends every session and cancels every link. Then check **People**, each client's portal contacts, **Connections** and **Authentication** before you tell anyone that it is back. For a lost device, use **Remove passkeys and codes** in the menu beside the person under **People**.

```sh
docker compose stop app
docker compose exec -T db dropdb -U hoursettle --maintenance-db=postgres hoursettle
docker compose exec -T db createdb -U hoursettle --maintenance-db=postgres hoursettle
docker compose exec -T db pg_restore -U hoursettle -d hoursettle < hoursettle.dump
docker compose run --rm app signout
docker compose up -d --wait
```

On a new computer, install Hoursettle with the same `.env` first. A backup from an older version is brought up to date when the app starts. One from a newer version is [refused](#update-it). Try a restore once before you need one.

In Windows PowerShell, `>` and `<` do not work with these files. Use a Bash shell such as Git Bash.

## Update it

Back up first, because an update can change the database, and an older version cannot read it afterwards.

```sh
git pull
docker compose pull
docker compose up -d --wait
```

If the app does not start, and `docker compose logs app` says **this database was last used by a newer version of Hoursettle**, an older version is running on a database that a newer one has updated. That happens after going back to an older version, or restoring a newer backup. The older version stops without touching your data, and so do its `unlock` and `signout` commands. Version 1.0.0 does not check this, so never go back to it without restoring. The message gives the numbers of the database migrations it does not have, and of the newest one that it has. Either:

- go forward again: set `HOURSETTLE_VERSION` in `.env` to the version you used last, or a later one, or remove it for the latest, and run the last two commands above; or
- stay on the older version, and [restore](#restore-it) the backup from before the update. Everything entered since is lost.

## Check on it

- `docker compose ps` shows `healthy` when it works. For a monitor, `/healthz` answers 200 while Hoursettle can reach its database.
- `docker compose logs app` shows every request and any error.
- An admin is locked out? [Let them back in](SIGN_IN.md#locked-out).
