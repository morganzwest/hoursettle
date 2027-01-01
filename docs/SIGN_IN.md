# Signing in

Admins set all of this up on the **Authentication** page. Changes to it need a sign-in from the last 15 minutes.

Two settings on the server come first:

- `HOURSETTLE_URL` is the address people open. Passkeys and SSO work only there.
- `HOURSETTLE_SECRET_KEY` encrypts the secrets behind authenticator codes and OpenID Connect. Without it, those two cannot be turned on.

## Passkeys

On by default. Each person adds their own under **Account and security**. A passkey already proves two things, the device and the person, so it never asks for a code as well.

Passkeys belong to the address in `HOURSETTLE_URL`. If its host name changes, people have to add new ones.

## Authenticator codes

| Setting | What happens |
|---|---|
| Off | A password is enough. |
| Optional | People can turn codes on for themselves. |
| Required | Anyone who signs in with a password must scan the QR code and set up an app first. |

Everyone gets ten recovery codes, each good for one sign-in. Five wrong codes lock that step for 15 minutes.

Codes apply to passwords only. With SSO, ask for a second step at your identity provider.

## OpenID Connect

1. At your identity provider, register a web application with the redirect address shown on the page.
2. Copy its issuer, client ID and client secret into Hoursettle.
3. Add your email domains. Nobody from another domain can sign in this way.
4. Turn it on and save. Hoursettle checks that the issuer answers.

Hoursettle asks for `openid`, `email` and `profile`, and accepts only an email address that the provider does not mark as unverified.

For Microsoft Entra ID, use the issuer with your tenant ID in it, `https://login.microsoftonline.com/<tenant id>/v2.0`. The shared `common` address does not work.

## SAML

1. Give your identity provider the entity ID and answer address shown on the page, or the metadata file.
2. Have it send the email address as the name ID, or as an attribute.
3. Paste its metadata into Hoursettle, or choose the file.
4. Add your email domains, turn it on and save.

People have to start from the Hoursettle sign-in page. Encrypted assertions, and starting from the identity provider, are not supported.

Hoursettle accepts an answer of up to 256 KB, which is far more than most providers send. If yours lists a very large number of groups, leave them out: Hoursettle does not read them.

## Who gets an account

SSO signs in anyone who already has an account with the same email address. With **Create accounts on first sign-in** on, new people from your domains become members with no team. With it off, invite them or add them over SCIM.

To turn passwords off, an admin first has to sign in with SSO. That proves it works before anyone depends on it.

## SCIM

1. Create a token on the page, and copy it. It is shown once.
2. Give your identity provider the token and the address shown.
3. Map the SCIM `userName` to the email address.
4. Add your email domains, turn SCIM on and save.

Removing or deactivating someone at the identity provider turns their account off here and signs them out. Their time stays.

What they can do when the account comes back depends on how that happens:

| What happens | Role, teams, projects and ways to sign in |
|---|---|
| The provider deactivates someone, and activates them again | Kept |
| The provider deletes someone, and adds the same email address again | Reset |
| The provider puts a different `externalId` on an account that is off | Reset, as it is for somebody else |
| An admin turns the account on again under **People** | Kept |

After a reset, the account is like a new one: a member with no password, passkeys, authenticator app, recovery codes or SSO link, and on no projects. They are on a team only once a group puts them there, or you do. Earlier sessions and links do not work. Time, invoices and the activity log stay with the account, and the log says that it was reset. Choose their role, teams and projects again if they need them.

API keys are not reset. They belong to the company, and go on working until you delete them under **Connections**.

Before you turn an account on again yourself, check its role and ways to sign in. They are for the person who had it before.

Groups that arrive are listed on the page. Link one to a team, and the group decides who is on that team. SCIM does not set roles, so choose managers and admins on the People page.

## Locked out

Run this on the server, with an admin's email address:

```sh
docker compose run --rm app unlock you@example.com
```

It turns passwords on, removes that admin's passkeys and authenticator app, and prints a link to choose a new password.

For anyone else, an admin can use **People** to email or make a password link, or to remove their passkeys and codes. Once [email](RUNNING.md#send-email) is on, people can also ask for a link from the sign-in page.
