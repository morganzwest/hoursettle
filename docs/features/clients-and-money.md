# Clients and money

Three things around the money in an agreement: asking a client for extra hours, being paid online, and knowing which clients make a profit. Each is optional, and nothing changes for a company that uses none of them.

## Why

A client who is surprised by a bill for extra hours argues with it. Today the question is asked by phone or email, and nobody can find the answer three months later. Once the invoice is out, the client has to set up a bank transfer and somebody has to notice it arrive. At the end of all that, nobody knows whether the work was worth doing.

It works if:

- a client agrees to extra hours before they are billed, and both sides can see who agreed, to what and when
- an invoice can be paid from the page it is on, and marks itself as paid
- an admin can see which clients make a profit, and nobody else can work out what a colleague costs

## What it must do

### Asking for extra hours

1. A manager can ask a client to agree to extra hours: how many, and why. It is about one agreement and one settlement period that is not closed yet, which can be one that has just finished.
2. It needs an agreement with a set number of hours that charges for hours over. Other kinds have nothing to agree to. Someone with prepaid hours buys more instead.
3. Extra hours come after the hours the whole period includes, with anything carried in. A second request comes after the first: 8 hours, then 5, makes 13.
4. The request fixes the rate and shows what those hours cost. The rate is the one that applies on the last day of the period. It says that the agreement still charges for any hours beyond them.
5. It goes to everyone at the client who can sign in to the portal, and any one of them can answer. If nobody can, it says why, also later if that happens while a request waits. The company can email them as well, if email is set up. That is chosen each time, and managers see if it did not arrive.
6. Only one request can wait for each agreement. A manager can withdraw it while it waits. An answered one stays as it is.
7. The client agrees or declines, and can add a note. If two people answer, the first counts and the other is told who did.
8. Declining asks the company not to do the hours. It says that hours already over can still be charged under the agreement, because they can.
9. A request always shows its hours and price. It shows how many hours have been used only to a client whose portal shows that.
10. Whoever asked gets an email with the answer, if email is set up. It has no amounts in it. The dashboard shows managers what is waiting, and the answers of the last week.
11. The record keeps the hours, rate, period, message and answer, and the name and email address of the person who answered, with the date and time. It stays if that person is later removed. It cannot be edited or deleted. Both sides can see it, with the ones that were withdrawn or came too late.
12. Closing the last month of the period closes a request that is still waiting. A new end date that changes the period withdraws it.

### What an agreed request does to the bill

13. **It does not add to the hours included, and is not a charge by itself.** At the end of the period the balance is worked out as before, and only hours that are over are billed. If a quiet month cancels them out, nothing is charged.
14. **It fixes the price.** Hours over are taken to be the agreed ones first, oldest request first. The invoice calls the rest "over, besides those you agreed to". They cost the rate the client agreed to, or the agreement's rate if that is lower by then. Any beyond them are charged as the agreement says.
15. An hour counts as agreed only if it is beyond what the period included when the client was asked. If the period turns out to include fewer hours, because the agreement ended early or a manager lowered them, the hours in between are ordinary hours over.
16. Agreed hours have a line of their own on the invoice. Waived hours come off the ones nobody agreed to first.
17. The month end review shows what was agreed, declined or not answered, and how many of the hours over were not agreed. Nothing stops a manager billing those: the agreement already allows it.
18. **An invoice that has been drafted or issued is never changed by an answer.** A closed period cannot have a request or an answer. Closing fails if an answer has changed the charge since the manager opened the review. If a month is reopened, whatever was agreed before still counts.
19. Everyone who sees the hours left on an agreement sees the extra hours agreed too, without any prices. It is shown as over only when it is past both, or past the first when the period now includes fewer hours than when they were agreed.

### Online payment

20. Off until an admin sets it up with the company's own Stripe account. Until then the portal has no sign of it.
21. An admin pastes a Stripe key and the signing secret of a webhook. The page gives the address and the events to choose in Stripe. Both secrets are encrypted with `HOURSETTLE_SECRET_KEY` and never shown again. Changing any of it needs a recent sign-in.
22. Turning it on checks the key by opening a payment page in Stripe and closing it again, and says in plain words what is wrong. If Stripe refuses or cannot be reached later, managers are told that clients cannot pay, as they are if something on the server stops it. That goes away once Stripe answers, or for a refusal once it opens a page again. An admin can check at once. Stripe sends a message about that, so the page can also say when it last heard from Stripe. It warns if something was paid since and no message came. A restricted key that can only use Checkout is enough, and is what the page recommends.
23. A test key can be used to try the connection, but offers nothing in the portal and never touches an invoice. A live key needs Hoursettle to have an HTTPS address.
24. An unpaid invoice in the portal then has "Pay". It opens Stripe's own page for the whole amount, in pounds. Card details never reach Hoursettle.
25. The company chooses the ways to pay in Stripe. Some, such as Direct Debit, take days. Until the money arrives the invoice says that a payment is on its way, cannot be paid again, is not called overdue, also in reports, and gets no reminders. If it fails, the client sees in the portal that nothing was taken and can pay again, and reminders wait a day. No email goes to the client about it, so managers are told, until somebody pays again or dismisses it. They are also told if the invoice was marked as paid meanwhile.
26. An invoice has one payment page open at a time, however many people press the button. It works for an hour, and pressing "Pay" after that makes a new one, once Stripe has said that the old one was not used.
27. An invoice is marked as paid only when Stripe says so, never because somebody came back from the payment page. The message has to be signed by Stripe within the last five minutes, and has to name this installation, a payment that was asked for, and the same amount and currency. If money comes that does not match, nothing is marked and managers are told.
28. Messages from Stripe can come twice, late or in the wrong order without doing any harm. If one never comes, Hoursettle asks Stripe itself, and finds out that money arrived or that a page was not used. That a slow payment failed is something only a message says. So one that has been on its way for 14 days is shown to managers, who can say that it did not arrive, whether or not Stripe can be asked.
29. Voiding an invoice, marking it as paid by hand, hiding it from the portal, or turning online payment off closes its payment page. If somebody pays a void or paid invoice in that moment, or a slow payment was already on its way, the invoice stays as it is and managers see that there may be money to send back. A hidden invoice cannot be paid online, but money already on its way still pays it.
30. Turning online payment off stops new payments, and follows the ones already made to their end. If they cannot be followed, managers are told why. A payment page that was open when the key stopped working is shown to managers a day later, as nobody can tell whether it was used. Once nothing is left unfinished, the keys can be removed. A key from another Stripe account is refused until they have. The page says when clients could not see an invoice to pay, because the portal is off or does not show invoices.
31. An invoice shows managers how it was paid online: who opened the payment page, the email address given to Stripe, when, how much, and the reference in Stripe.
32. Refunds are made in Stripe. A manager then marks the invoice as unpaid, and voids it if it is no longer owed. A late message from Stripe does not mark it as paid again.
33. An invoice under 30p or from £1,000,000 cannot be paid online, because Stripe does not take it.
34. If the company also uses Xero or QuickBooks, an invoice is not paid twice. One that is paid there is paid here, and its payment page closes. One that is partly paid there, or void there, cannot be paid online, because the page would ask for all of it. A part payment still counts after the accounts are disconnected. If the money was already on its way, managers are told that there may be some to send back. They are told as well if the accounts say it was paid before the payment page was opened, or while the money was on its way. An invoice that was paid online stays paid if a payment is removed in the accounts, unless somebody has marked it as unpaid since. The activity log says so. A part payment that shows up in the accounts after the invoice was paid online is only in the log, as it may be the same money less Stripe's fee. Managers are asked to look if it had been paid twice, or if it becomes unpaid although money came online before. Hoursettle never records a payment there. If a client pays while the invoice is being voided there, it is void in both, and managers are told to send the money back.
35. `HOURSETTLE_CONNECTIONS=off` on the server stops everything to do with Stripe, along with webhooks and accounting. It is for test copies and restored backups: a copy could close payment pages that clients have open, and a restored backup does not know what was paid since.

### Profit

36. Only admins can see any of it, or know that costs exist. What a person costs is pay information. It is in no report, export, saved report or search that others can open, and the activity log says that a cost changed but never the figure.
37. An admin sets what an hour of each person's time costs the company. A new figure starts on a date, so a pay rise does not rewrite last year. The first one covers all their time. Nothing is a different answer from £0.
38. For each client, over whole months: hours, invoiced, cost, profit and margin. The total includes internal work, which costs money and earns none.
39. Invoiced is what was issued for those months, before tax. A fixed price, or a block of prepaid hours, counts in the month its invoice was issued, and the work on it in the months it was done. Drafts and void invoices do not count. On an invoice for several months, added lines and discounts are shared among them in proportion to what each was charged.
40. Cost is all the time that counts in those months, whether or not it was billable, at what each person cost on the day they worked. Time added late counts in the same month as it does on the invoice.
41. It says when a figure is not the full story: months not invoiced yet, a fixed price not invoiced yet, a fixed price or prepaid hours whose work and invoice are in different months, a top-up that is still a draft, hours over that are charged when a longer period ends or that come from before these months, and time by people with no cost set. The total says so too. A client with time that has no cost has no margin, and comes below those that are complete.

## Left out

- Part payments and credit notes. An invoice is paid in full or not at all.
- Paying several invoices at once, saved cards and paying by itself each month.
- Refunds and disputes from inside Hoursettle. They are done in Stripe.
- Recording an answer given by phone. The point of the record is that the client gave it.
- Choosing which contacts may agree or pay. Anyone invited to the portal can. Their name is on the record.
- Overheads, expenses and forecasts. Profit here is invoices less people's time.
- A download of profit, so that cost figures stay on one page.

## How it should feel

**Asking.** On an agreement, each period that is not closed has "Ask for extra hours". A small dialog has the hours, a message and a switch to email it. If the client is over already, the hours over are filled in. Below it, one line says what the client will see: "8 extra hours at £100.00 an hour is £800.00, before VAT." Afterwards the period shows "Waiting for Harbour to answer", then "Rhea Cole agreed to 8 extra hours, 3 March at 10:42."

**Answering.** At the top of the portal, before anything else: who is asking, for how many hours, why, and what they cost. "Agree" and "Decline" sit together. Each asks once more, in a few words, and has room for a note. The answer then stays on the page, under "Extra hours".

**Setting up Stripe** (Settings, Online payment). Three steps on one page: get a key, add the webhook, paste both. The address to copy is there, and so are the names of the events. The saved keys show as "Saved. Type to replace it". Once it is on, the page says when Stripe last sent a message, or that none has come yet.

**Paying.** "Pay £2,160.00" is the main button on an unpaid invoice in the portal, and "Download PDF" stands beside it. Coming back from Stripe, the page says "Thank you. Invoice 0012 is paid." If Stripe has not confirmed it yet, it says so and keeps looking for a while. Emails about the invoice say "View and pay".

**When money comes that should not.** A line at the top of Invoices for managers: "£2,160.00 arrived for invoice 0012 after it was voided. Send it back in Stripe." It stays until somebody marks it as dealt with. Saying that a payment did not arrive asks once more, because the client can then pay again.

**Profit** (Billing, Profit). The total at the top, then a table with the most profitable client first. A loss is in the warning colour, with a minus sign. "Costs per hour" opens a list of people with one figure each. With nobody's cost set, the page explains what the figure means and starts there.

## Who can do what

| | Client's contact | Member | On a team that sees money | Manager | Admin |
|---|---|---|---|---|---|
| Agree or decline, pay | Own company's | | | | |
| See extra hours agreed, without prices | Yes | On their projects | Yes | Yes | Yes |
| See requests and their prices | Own company's | | Its clients | Yes | Yes |
| Ask for extra hours, withdraw | | | | Yes | Yes |
| See how an invoice was paid online | | | | Yes | Yes |
| Set up Stripe | | | | | Yes |
| Costs and profit | | | | | Yes |

Staff who check what a client sees can look at a request, but not answer it. They see no "Pay".
