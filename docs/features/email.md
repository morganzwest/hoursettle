# Email

Hoursettle can send email through the company's own mail server. It is off until an admin sets it up, and everything keeps working without it.

## Why

Today every invoice is saved as a PDF and attached to an email by hand, and every invite, password reset and portal link is copied into one. Late invoices are chased only if somebody remembers.

It works if:

- issuing an invoice and getting it to the client is one step
- nobody has to ask an admin for a password link
- a late client hears about it on time, politely, and never by mistake

## What it must do

### Mail server

1. An admin enters a server (SMTP), how it is encrypted, a sign-in if it needs one, and who mail comes from. Replies can go to a different address, and a copy of every invoice and reminder can go to one of the company's own.
2. Turning email on checks the connection and sign-in first, and says in plain words what went wrong.
3. A test goes to the admin's own address, using what is on screen, before it is saved.
4. The password is encrypted with `HOURSETTLE_SECRET_KEY` and never shown again. Email cannot be turned on without that key.
5. The saved password works only with the server, port, encryption and username it was entered for. Changing one asks for it again, for a test too, so nobody can point it at a server of their own to read it.
6. Mail without encryption is allowed only to a server on the same machine or private network, and never with a password.
7. Email cannot be turned on while Hoursettle's own address is `localhost`, because the links in it would not work. A mail server on the same machine or network is the exception, for trying it out.
8. `HOURSETTLE_EMAIL=off` stops all sending, whatever the settings say. It is for test copies and restored backups. Whatever was waiting is dropped and says so, reminders due meanwhile are left out, and none goes until the day after email is back. Managers see that nothing is being sent.

### Sending

9. Mail waits in a queue, so a slow or broken server never holds anybody up.
10. If the mail server cannot be reached or refuses the sign-in, everything waits, and admins and managers see that email is not working and why. If it refuses one message, that one fails and the rest carry on. A busy server is tried again.
11. Whatever has not gone after a day has failed. It never turns up late as a surprise.
12. Turning email off stops whatever is waiting. Invoices and invites that never went say so.
13. Admins see what was sent, to whom and when, and what failed and why, for the last 90 days. An invoice keeps its own record of when it was emailed.
14. Invoices and reminders are written when they are sent, from the invoice as it is then. Messages with a secret link are encrypted while they wait, and wiped once they are sent or have failed.
15. Restarting the server loses nothing, and each message is sent once. If Hoursettle dies in the moment between sending and noting it, that one message can be sent twice. If the mail server takes a message and never confirms it, it is not sent again, and the page says to check whether it arrived.

### Accounts

16. Invites, password links and portal links can be emailed or, as now, copied. If the link stops working before the email goes, because it was replaced, the portal or passwords were turned off, or the account was deactivated, the email is not sent.
17. A new link from an admin, a new password, or turning the account off, ends every link from before. So does a new address from SCIM.
18. The sign-in page offers "Forgotten your password?" when email is on and passwords are allowed. The answer is the same whether or not the address is known. The email goes within a few seconds, not at once, so that nobody can tell from how busy the server is. An account gets at most one link in five minutes and five in a day, and asking does not cancel a link they already have.
19. Someone who does not use a password gets an email that says so, not a link.
20. The portal's sign-in page works the same way, for contacts whose portal is on.
21. An invite that could not be emailed says so next to the person's name.

### Invoices

22. An issued invoice can be emailed with a PDF attached, to up to five addresses. A manager can change who it goes to and the message. The number, amount, due date and the client's reference are added below the message, so nobody can mistype them.
23. A draft can be issued and emailed in one step.
24. A client can have a separate address for invoices. Without one, their contact's is used. The message greets the contact by name only when it goes to them.
25. A recipient who can sign in to the portal and see invoices there gets a button that opens it. Nobody else does.
26. Voiding an invoice stops any email about it that is still waiting.
27. The invoice shows when it was emailed, to whom, and whether it failed. The page that lists invoices names any that did not reach everybody. A reminder that arrives later does not hide that. "Email again" offers only the addresses that failed.
28. An email about a paid invoice says when it was paid, not that money is due. The company's copy says that it is one, and who the original is for.
29. The same PDF can be downloaded by staff, and by clients in the portal. Once an invoice is paid or void, it no longer says that money is due or how to pay. It can show the Latin, Greek and Cyrillic alphabets. It cannot show others, such as Arabic, Hebrew, Chinese, Japanese and Korean, and has a question mark for each letter it lacks. A draft says which words those are and where, before it is issued. That does not stop it.

### Late payment reminders

30. Off until an admin turns them on. A company chooses up to three days, counted from the due date. They start as 3, 10 and 21.
31. Reminders go out from 9 am to 6 pm on weekdays. One due at a weekend goes on Monday.
32. Each one has the invoice attached, and says how much is owed and how late it is on the day it goes. The company can add a sentence of its own.
33. An invoice gets each reminder once, and never two in a day. If several are due, only the latest is sent.
34. No reminder goes out on the day somebody makes it possible: by turning reminders on, changing the days, starting them again for a client or an invoice, adding a missing address, emailing the invoice, or marking it as unpaid. One whose day had already come is left out, even if it was waiting to go. So there is always time to check the list, and never a pile of them.
35. They stop when the invoice is paid or voided, even if one is already waiting to go. An invoice for nothing gets none.
36. They go to whoever the invoice was last emailed to, and to whoever the time before did reach if that one missed somebody, not counting the company's own people and addresses, otherwise to the client's address for invoices. The invoice says who that is. With no address, none is sent, and it says that instead.
37. The Invoices page shows managers the reminders that go next, before they go, so that they can mark one as paid or stop it. That is the last chance to catch a payment nobody has recorded.
38. A manager can stop reminders for one invoice, or pause them for a client, and start them again. Those missed in between are not sent.

## Left out

- Reading email. A message that bounces goes back to the from address, and the Email page says so.
- Signing in to a mail server with Google or Microsoft accounts (OAuth). An app password or a relay works.
- Templates with fields to merge. The message for each invoice can be edited, and reminders take a sentence of the company's own.
- Counting who opened a message. It needs tracking pictures, which are unreliable and unwelcome.

## How it should feel

**Setting it up** (Settings, Email). One page: mail server, late payment reminders, and recent email. Choosing the encryption fills in the usual port. "Send a test" sits beside the settings, and its answer appears next to it. While email is off, reminders stay hidden. Once reminders are on, the page says when the first one goes and how many invoices are late.

**Emailing an invoice.** "Issue invoice" on a draft opens one small dialog: who it goes to and the message, both filled in. "Issue and email" is the main button and "Issue only" the other. With email off, issuing works as it does today, in one click. An issued invoice has "Email" beside "Download PDF". On a phone, everything but the main button moves into a menu.

**Knowing what happened.** A line above the invoice, never printed: "Emailed to accounts@harbour.example, 3 March." While it waits, the line says so. If it failed, the line gives the reason, and "Email again" opens the dialog to fix the address. Below that: who gets the next reminder and when, with "Stop reminders".

**Before a reminder goes.** A line at the top of Invoices: "3 reminders go out on Friday 10 April." It opens a list with the amount, "Mark as paid" and "Stop" for each.

**A client's settings.** "Edit client" has the address for invoices, and a switch for reminders once the company uses them.

**Inviting somebody.** "Send invite" is the main button. "Make a link instead" is there for anyone who would rather send it themselves.

**Forgotten password.** A link under the form asks for an email address, then says: "If that address has an account, a link is on its way. It works for 24 hours."

**The messages.** Plain and short, with the company's name at the top, one clear button, and the address behind it written out below. Each has a text version. A reminder's subject is "Reminder: invoice 0009 from Ridgeline Consulting". Nothing in an invoice email or reminder mentions Hoursettle.

## Who can do what

| | Member | Manager | Admin |
|---|---|---|---|
| Ask for their own password link | Yes | Yes | Yes |
| Email invoices, see and stop reminders | | Yes | Yes |
| Email portal links | | Yes | Yes |
| Email invites and password links to staff | | | Yes |
| Mail server, when reminders go, history | | | Yes |

Changing the mail server also needs a sign-in from the last few minutes, like the rest of access.
