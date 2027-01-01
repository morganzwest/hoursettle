# Invoices

A draft invoice can be changed before it goes, a client's agreements and projects can share one invoice, and a single invoice can be kept out of the client portal.

## Why

Today a draft holds exactly what the month came to. A one-off charge, a goodwill discount or a line of explanation means making the invoice somewhere else. A client with a monthly agreement and two projects gets three invoices, three emails and three reminders for one month. And the portal shows every invoice or none, so one that is still being talked over cannot wait.

It works if:

- the invoice that goes out needs no fixing in another program
- a client with several agreements can get one invoice, and still see how each part was worked out
- nothing the client has already been sent ever changes

## What it must do

### Changing a draft

1. A manager can add up to 50 lines to a draft, counting discounts. Each has a description and an amount of £0 or more. What came from the agreements cannot be edited. To change that, reopen the month.
2. A discount has a description and is an amount or a percentage. A percentage is of everything charged on the invoice, before other discounts, to the nearest penny. It is worked out again whenever the charges change, but see rule 10.
3. **Discounts come off before tax.** Tax is worked out once, on what is left, as the invoice already does. This is the usual rule for a discount given on the invoice itself.
4. **An invoice cannot go below zero.** A discount never takes off more than there is left to take. Saving discounts that come to more than the charges is refused. If they come to more later, because a month was moved out or reopened, the draft says so and cannot be issued until they are changed.
5. An invoice for exactly nothing can be issued. It counts as paid from that day, so it is never late and gets no reminders.
6. A draft can have a note, up to 1,000 characters. The client sees it on the invoice, below the total.
7. Once issued, nothing on an invoice changes but its status and whether the portal shows it.
8. Whoever saves a change, combines or issues must be looking at the latest version. If somebody else has changed a draft, or another month has joined it, they are asked to look again, and what they typed is kept. The dialog that issues a draft names what is on it and its total.

### One invoice for several agreements

9. On a draft, a manager can bring in the same client's other drafts. What was charged, any added lines, the discounts and the notes all move across. The others are gone, and no number is used up.
10. **Combining adds up**: the total before tax is what the drafts came to together. So each discount becomes the amount it came to, and a percentage says of what, such as "10% of £1,200.00". The dialog says so first. A draft whose discounts do not fit, or that has a discount while a month on it is open again, cannot be combined until that is put right.
11. A combined invoice groups its lines under each agreement and month, with what each came to, and shows how the hours were worked out for each one. An invoice for one agreement looks as it always has.
12. Any agreement on a combined draft can be moved out to a draft of its own. Added lines, notes and discounts stay where they are.
13. A client can be set to get **one invoice for everything**. Closing a month, or invoicing a fixed price, then adds to the oldest draft that is waiting for that client, as in rule 10, and Month end says that it did. It starts off, and turning it on changes no draft there already.
14. Charges do not join a draft that is hidden from the portal, one that was moved out or drafted again, one that a manager has set not to take them, or one that could not be combined. They start a new one.
15. For such a client, a draft names the agreements whose month has finished but is not closed yet. It can be issued anyway.
16. Each month of an agreement, and each fixed price, is on one invoice at a time. A void one does not count. A top-up of [prepaid hours](agreements.md) always has an invoice of its own, which is never combined or drafted again.
17. Reopening a month deletes its draft, if there was nothing else on it. If there was, the draft stays and **keeps a place** for the month: closing it again puts the new charges there. Until then the draft cannot be issued. The place can be taken off instead, and the draft goes if that was all.
18. Voiding releases every month and fixed price on the invoice, so each can be reopened or invoiced again.
19. A void invoice can be **drafted again**: a new draft with the same contents, to correct and issue under a new number. Anything that has been reopened or invoiced since is left out, and named. If nothing is left, there is no button.
20. Month end marks a closed month whose invoice was voided as "Not invoiced", and leads to that invoice. Below the list it names every earlier month and fixed price whose invoice was voided in the last 400 days and is on no other.
21. An invoice is for whole agreements, so team members who can see a client's money see all of it.

### Showing it in the portal

22. Each invoice has a "Show in portal" switch, on unless a manager turns it off. It can be set on a draft too, so that an invoice never appears for a moment first. Drafts and void invoices are never in the portal, whatever it says.
23. A hidden invoice is not in the client's list or in what they have to pay. Its page and PDF answer as if it did not exist, for contacts and in the preview.
24. An email or reminder about a hidden invoice has no button to the portal. The PDF is still attached. Hiding does not stop reminders, because the money is still owed. The page says both, beside the switch.
25. Staff see which invoices are hidden, in the list and on the invoice.
26. **A draft made from another keeps its setting**, so moving out and drafting again never show what was hidden. Combining hides the result if any of the drafts was hidden, and the dialog says so. If a hidden invoice was voided, the next one for the same month or fixed price starts hidden too.

### Everywhere else

27. Lists, search, the CSV file and Excel name every agreement on an invoice. If they are all for one month, that is the invoice's month. If not, each name has its month.
28. The invoices report counts what was invoiced, after discounts and with added lines. The agreements report still counts what the agreements came to, before either.
29. The activity log says who changed, combined, split or drafted again, and who hid an invoice.
30. Existing invoices keep their contents, numbers and totals.

## Left out

- Invoices with no agreement behind them. Add a line to a draft instead.
- Changing the words or amounts that came from an agreement. Waive overage at month end, or give a discount.
- Quantities and unit prices on added lines, and a different tax rate for one line.
- Credit notes and part payments.
- Combining invoices that are already issued.
- An invoice for a month that had nothing to charge. It makes no draft, so a one-off charge waits for the next one.

## How it should feel

**A draft** has two buttons: "Edit" and "Issue invoice". Edit opens a dialog with the added lines, the discounts, the note, and the new total before tax as you type.

**The box above a draft** says first what needs doing, and which words the PDF cannot show, then what is on it, then has the switches. If the client has other drafts, it says "Harbour has 2 other drafts, for £4,130.00 before VAT" with "Combine", which opens a list of them, all ticked. On a combined draft it lists what is on it, each with "Move out". On a phone that list is folded away.

**The switch.** "Show in portal" sits in the box above an invoice, beside what was emailed. It is there only for a client that has the portal, or when the invoice is hidden. If the client cannot see invoices there at present, it says so. It takes effect at once.

**A client's settings.** "Edit client" has the switch "One invoice for everything".

**Voiding** says what it releases, and that the invoice can be drafted again. A void invoice then has a "Draft again" button.

## Who can do what

| | Team that sees money | Manager | Admin |
|---|---|---|---|
| See drafts, discounts, notes, and whether an invoice is hidden | Yes | Yes | Yes |
| Change, combine, move out, issue, draft again | | Yes | Yes |
| Show or hide in the portal | | Yes | Yes |

Other members see none of it. In the portal, a contact sees the lines, discounts and note of an issued invoice, and nothing of what was changed or by whom.
