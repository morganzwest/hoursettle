# Running Hoursettle

You need a computer with Docker that stays on. For use outside that computer, you also need a domain name.

## Install it

1. Copy `.env.example` to `.env`. Set `POSTGRES_PASSWORD` and `HOURSETTLE_SECRET_KEY`, which the file explains how to make.
2. Run `docker compose up --build -d --wait`.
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
| `HOURSETTLE_SECRET_KEY` | Encrypts the secrets behind authenticator codes and OpenID Connect. If it is lost or changed, both have to be set up again. |
| `HOURSETTLE_URL` | The address people open. Passkeys and SSO work only there, and passkeys need a name, not a number. |
| `HOURSETTLE_PROXY` | `true` if every request comes through a proxy. |
| `COMPOSE_PROFILES` | `https` starts the HTTPS server included. |
| `TZ` | Decides when a day, and so a month, ends. |

Everything else is set inside Hoursettle.

## Back it up

Everything is in the database, including the logo. This writes it to one file, and people can carry on working meanwhile:

```sh
docker compose exec -T db pg_dump -U hoursettle -Fc hoursettle > hoursettle.dump
```

Run it every day from a scheduler, and keep copies on another computer. Keep a copy of `.env` too, somewhere safe. The backup holds clients' details and invoices, so treat it as confidential.

## Restore it

This **replaces everything** in Hoursettle with the backup.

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
docker compose up --build -d --wait
```

## Check on it

- `docker compose ps` shows `healthy` when it works. For a monitor, `/healthz` answers 200 while Hoursettle can reach its database.
- `docker compose logs app` shows every request and any error.
- An admin is locked out? [Let them back in](SIGN_IN.md#locked-out).
