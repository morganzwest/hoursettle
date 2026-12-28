# Running Hoursettle

You need a computer with Docker that stays on. For use outside that computer, you also need a domain name.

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
| `HOURSETTLE_SECRET_KEY` | Encrypts the secrets behind authenticator codes, OpenID Connect and email. If it is lost or changed, all three have to be set up again. |
| `HOURSETTLE_URL` | The address people open. Passkeys and SSO work only there, and passkeys need a name, not a number. Links in email lead there. |
| `HOURSETTLE_EMAIL` | `off` stops all email, whatever is set inside Hoursettle. |
| `HOURSETTLE_PROXY` | `true` if every request comes through a proxy. |
| `COMPOSE_PROFILES` | `https` starts the HTTPS server included. |
| `TZ` | Decides when a day, and so a month, ends. |
| `HOURSETTLE_VERSION` | Stay on one version, such as `1.0.0`, or `1.0` for its fixes only. Without it, `docker compose pull` gets the latest. |

Everything else is set inside Hoursettle.

## Send email

Email is optional. It needs `HOURSETTLE_SECRET_KEY`, and `HOURSETTLE_URL` set to the address people use.

1. Get the SMTP details from whoever provides your email: a server, a port, a username and a password. Google and Microsoft may want an app password, or an administrator to allow it. A relay such as Amazon SES or Postmark works too.
2. In Hoursettle, open **Email**, fill them in and choose **Send a test**.
3. Turn on **Send email** and save.

Use a from address that your mail server is allowed to send for. Messages are much less likely to land in junk if the domain has SPF and DKIM records for that server.

Late payment reminders are off until you turn them on, on the same page.

## Back it up

Everything is in the database, including the logo. This writes it to one file, and people can carry on working meanwhile:

```sh
docker compose exec -T db pg_dump -U hoursettle -Fc hoursettle > hoursettle.dump
```

Run it every day from a scheduler, and keep copies on another computer. Keep a copy of `.env` too, somewhere safe. The backup holds clients' details and invoices, so treat it as confidential.

## Restore it

This **replaces everything** in Hoursettle with the backup.

**If Hoursettle sends email, put `HOURSETTLE_EMAIL=off` in `.env` first.** The backup does not know about payments marked or email sent since, so clients who have paid could be chased, and email that was waiting could go twice. After restoring, bring payments up to date, then remove the line and run `docker compose up -d` again. What was waiting is dropped, reminders due while it was off are left out, and none goes until the day after. For a copy that you only want to try something on, keep `HOURSETTLE_EMAIL=off`.

```sh
docker compose stop app
docker compose exec -T db dropdb -U hoursettle --maintenance-db=postgres hoursettle
docker compose exec -T db createdb -U hoursettle --maintenance-db=postgres hoursettle
docker compose exec -T db pg_restore -U hoursettle -d hoursettle < hoursettle.dump
docker compose up -d --wait
```

On a new computer, install Hoursettle with the same `.env` first. A backup from an older version is brought up to date when the app starts. Try a restore once before you need one.

In Windows PowerShell, `>` and `<` do not work with these files. Use a Bash shell such as Git Bash.

## Update it

Back up first, because an update can change the database, and an older version cannot read it afterwards.

```sh
git pull
docker compose pull
docker compose up -d --wait
```

## Check on it

- `docker compose ps` shows `healthy` when it works. For a monitor, `/healthz` answers 200 while Hoursettle can reach its database.
- `docker compose logs app` shows every request and any error.
- An admin is locked out? [Let them back in](SIGN_IN.md#locked-out).
