# Connections

Hoursettle can take in what a company already has, tell other programs what happens, answer their questions, and keep Xero or QuickBooks up to date. All of it is off or empty until somebody uses it.

## Why

A company that moves to Hoursettle has clients, projects and years of time in a spreadsheet, and types them in again. Then every invoice is typed a second time into the accounts, and every payment is copied back by hand. Anything else they want to connect has nothing to connect to.

It works if:

- moving in takes an afternoon, and nobody is afraid to press the button
- an invoice is entered once, and never appears twice in the accounts
- another program can be given exactly what it needs, and no more

## What it must do

### Import

1. A manager can import clients, projects or past time from a CSV file, one kind at a time. Each has an example file to start from. The page says what order to do them in: clients, people, agreements, projects, then time.
2. Choosing a file shows what would happen and saves nothing: what is new, what is already there, and what is wrong, with the line numbers that a spreadsheet shows and how to put it right. The same problem on many lines is shown once.
3. Everything new in a file is saved, or nothing is. While a line has a problem, the file cannot be saved.
4. If anything changes between the preview and saving, nothing is saved, and the preview is shown again.
5. Columns are found by their headings, in any order. The usual names from other tools work too. A column that is not used is named, so a misspelt heading is noticed. A file of time or projects chosen as something else is refused.
6. Files are read as Excel saves them: with or without a byte order mark, in UTF-8, UTF-16 or Windows' own encoding, separated by commas, semicolons or tabs, with quoted line breaks. An Excel workbook is not a CSV file, and the page says how to save one. Dates are read day first (31/03/2026, 31-Mar-26, 2026-03-31), and the preview writes them out. Times can be 1.5, 1,5, 1:30, 1:30:00 or 1h 30m. One comma before exactly three digits, as in 1,250, could mean 1250 or 1.25, so it is a problem. A dot is always a decimal point. Hours and minutes can be in columns of their own. Whole hours beside fewer than 60 minutes are added together, and the preview says so. Time exported from Reports as CSV has the same length in both, and can be imported as it is. In that file, known by its "Counts in" column, the two are never added together: if they do not agree, the line has a problem. To correct a length there, change one and empty the other. If quotation marks do not match, the file is refused, so that no line is lost inside another. A line with more columns than there are headings is a problem, as a comma has cut something in two. Time without a description takes the task, or else the project's name, and the preview says so.
7. A client is recognised by name, and a project by its client and name. One that is there already is left as it is, never changed. If two match, the line has a problem. Nothing is guessed.
8. Time belongs to a person (by email, or full name), a client and a project that are already in Hoursettle. People who have left and archived projects count. It cannot be in the future. Clients and projects that are missing can be downloaded as a file to import.
9. An admin can choose to add the people who are missing, by email address. They are added as people who have left: they cannot sign in unless an admin turns their account on.
10. Importing time twice does not double it, even if some of it has been changed since. Time that was typed in by hand counts as already there. Two lines in one file that are the same are both kept, and the preview points them out.
11. An import of time can be undone in one go, until any of it is in a closed month. The page lists the last 20 imports, and any of time from the last three months.
12. Imported time never counts in a month that is closed, and is never moved into a later one, so no invoice changes. Time from a closed month, or from outside its agreement, is a problem, until the manager chooses to save such time as not billable.
13. Old time is not charged again by surprise. The manager can say up to which day time has already been billed, and everything up to then is not charged again. It is saved as not billable, unless the agreement says that those months were invoiced elsewhere: then the hours still count towards their period. If an agreement would still be invoiced for those months, the preview says so, as its fee would be charged twice. If billable time falls in a finished month that is still open, the preview says which clients it will be billed to, or whose prepaid hours it uses up. Old time sends no alerts about periods that are over.
14. A file can hold up to 20,000 lines of time, or 2,000 clients or projects, and 5 MB.
15. The activity log says who imported what, from which file, and who undid it.

### API keys

16. An admin can make a key for another program, with a name, what it may do, and an optional last day. The key is shown once. Hoursettle keeps only a hash, and the last four characters to recognise it by.
17. What a key may do is chosen from: clients and projects, time, and agreements and invoices, each either to see, or to see and change. Changing invoices means marking them as paid, not paid or void.
18. Only a key that may see agreements and invoices ever receives an amount, a rate, an agreement, or anything about how a client pays. No key can change where invoices are sent, or what a project is billed under. If a key changes the email of a contact who receives the invoices, those still go to the old address, until a person changes it. Alerts to the client about their hours are paused then, as they would tell the new address about the agreement, until a person turns them on again. It cannot give a client who has no address their first one. It can give one to a client it adds, who has nothing to be invoiced for yet.
19. A key works for the whole company, for every client, and goes on working if the admin who made it leaves. No key can reach people's accounts, sign-in, company settings, connections or other keys. A key for time can list people's names, and nothing else about them.
20. Time logged through a key belongs to a person, and follows the rules they would: their projects, their open months. It cannot be logged for people who have left.
21. The list shows when each key was last used, and who made it. Deleting a key stops it at once. A key stops at the end of its last day.
22. The API has its own address (`/v1`), and its replies change only by adding to them. It ignores browser sessions, and the web app ignores keys. A key can make 300 requests a minute.
23. Everything changed with a key is in the activity log under its name.

### Webhooks

24. An admin can give up to ten addresses to tell when something happens, and choose what: a client or project is added or changed, a month is closed or reopened, an invoice is issued, paid, marked as not paid, or voided.
25. A message says what happened, when, and to which record, by its number in the API. It holds no names, amounts or text. The receiver asks for those with a key, so a message that goes astray gives nothing away.
26. Each message is signed the way the Standard Webhooks specification describes, with the time inside the signature, so that ready-made libraries can check it and old messages cannot be replayed. The signing secret is shown once and stored encrypted.
27. Addresses must be https, without a username or password in them. Hoursettle connects only to public addresses, and checks the address it is really connecting to, not just the name. Private, local, link-local and cloud metadata addresses are refused. It does not follow redirects, waits ten seconds at most, and neither reads nor shows what comes back, only the status.
28. A message that is not accepted is tried again after 1 minute, 5 minutes, 30 minutes, 2 hours, 6 hours and 12 hours. Then it has failed. One bad address does not hold up the others, or email.
29. The page shows the last 30 days of messages for each address: what, when, the answer, and why it failed. It says which addresses are not working. An admin can send one again, try one that waits now, or send a test. Correcting an address tries what waits for it.
30. A message can arrive twice, or out of order. Each has an id, so the receiver can tell.
31. Turning an address off, or deleting it, drops what is waiting for it.

### Xero and QuickBooks Online

32. A company connects one of them at a time. An admin enters the company's own app details, signs in there, and comes back connected. The app's secret and the tokens are encrypted with `HOURSETTLE_SECRET_KEY` and never shown. The saved secret works only with the app it was entered for.
33. Hoursettle asks for the least it needs: invoices and contacts, and reading settings. Disconnecting tells the other side to forget the connection too.
34. The books must be in pounds. In QuickBooks, the company must be outside the United States, and have custom transaction numbers on, because invoices keep Hoursettle's numbers.
35. Nothing is sent until an admin chooses where sales go (an account in Xero, a product or service in QuickBooks) and which tax rate there matches Hoursettle's. Only rates with the same percentage are offered. The page says so if Hoursettle's next invoice numbers are already used there. If an invoice has a rate nobody has matched, it waits and says so.
36. After that, each invoice is sent when it is issued, unless an admin turns that off. Any issued invoice can be sent by hand. Drafts, void invoices and invoices for nothing are not sent. Unpaid ones that were issued before connecting, or while sending was off, are listed for a manager to send if they want.
37. An invoice arrives approved and awaiting payment, with the same number, dates, reference, lines, tax and total. If the total there is different, by even a penny, Hoursettle says so.
38. **An invoice is never created twice.** Hoursettle looks for the number there first. If it finds the same invoice (client, dates and total), it uses that one. If it finds a different one, it stops and says so. If a request ends without a clear answer, it does not send again. It looks until it finds the invoice, and only after seven minutes without it, when the first request can no longer succeed, does it send again.
39. A client is matched to a contact there with the same name, once, and remembered. If there is none, the invoice waits, and a manager chooses a contact from those there, or adds the client. Whatever else waits for the same client goes too. That choice can be changed for later invoices, also from a draft, a void one, or one that stopped. Hoursettle never changes a contact that exists.
40. Every hour, and when somebody asks, Hoursettle checks what has been paid. When an invoice becomes paid there, it becomes paid here, on the same date, and its reminders stop. If that payment is later removed, it becomes unpaid again, unless it was paid online.
41. Only a change there changes anything here. If a manager marks an invoice as paid or not paid here, that stays until something new happens there. Hoursettle never records a payment there, and says so when the two differ.
42. Part payments do not change an invoice. It stays unpaid, and says "£400.00 of £1,200.00 is paid in Xero". Its reminders stop, because they would ask for all of it. So they do if it is marked as not paid here while part of it is paid there.
43. No reminder goes out about an invoice in Xero or QuickBooks unless its payments were checked in the last day. It waits, and the page says why.
44. Voiding an invoice voids it there first. If it has a payment there, or the service cannot be reached, nothing is voided in either place, and the page says why. After disconnecting, it is voided here only, and says so. Connecting to the same books again finds it still there, and says to void it there too.
45. An invoice voided or deleted there is not voided here, because that would change what is billed. The invoice says so, and its reminders stop.
46. If the service cannot be reached or is busy, everything waits and is tried again. If it signs Hoursettle out, managers and admins see that it must be connected again. If it refuses one invoice, that one stops with the reason, and the rest carry on.
47. Connecting to a different set of books starts afresh: nothing sent to the old one is confused with the new.

### All of them

48. `HOURSETTLE_CONNECTIONS=off` stops webhooks, accounting and [online payment](clients-and-money.md), whatever the settings say, and nothing waits to be sent later. It is for test copies and restored backups.

## Left out

- Matching columns by hand, and changing existing records by import. Renaming a heading takes a moment, and a bad file should not be able to spoil good records.
- Importing agreements, invoices or people who still work there. There are few of the first, the second are legal records, and people are invited.
- Telling old time that was billed elsewhere from time that was never billable. Both are "not billable".
- Keys that belong to one person or one client, and changing agreements through the API.
- Part payments and credit notes. An invoice settled there in any way is paid here.
- Books in other currencies, and invoices going the other way.

## How it should feel

**Import** (Work, Import). Three steps on one page: choose what, choose or drop a file, look. The preview starts with one sentence: "126 lines are new and 4 are already there." If something is wrong, that comes first, in plain words: "Lines 12, 40 and 41: nobody here is called S. Okafor. Use their email address." Then the button waits, and says why. Below is a table of what will be saved. The button says exactly what it does: "Save 126 lines of time". Afterwards, the page lists the import, with "Undo".

**Connections** (Settings, Connections). Three tabs: Accounting, API keys, Webhooks.

**Accounting.** Two choices at first, Xero and QuickBooks, each with a line on what it does. Choosing one shows three steps: make an app there (with the address to paste into it), enter its details, connect. If signing in is cancelled or goes wrong, the page says so in a sentence, and the details are kept. Once connected, it says to which books, and "Choose where sales go to start sending" until that is done.

**An invoice.** One line above it, beside the one about email: "In Xero. Not paid there, checked today at 10:42." If something is wrong, the reason, and the buttons that help. For an invoice that is there, "Mark as paid" is no longer the main button, because payments come from there.

**Invoices.** A line at the top when something needs a person: "2 invoices are not in Xero." It opens a list with the reasons and what to do. "Check for payments" is in the same place.

**API keys and webhooks.** A short list each. Making one opens a small dialog, then shows the secret once with a button to copy it. A webhook opens to show its recent messages.

**On a phone** each table keeps its first column, its status and its button, and the rest moves under the first column or away.

## Who can do what

| | Member | Manager | Admin |
|---|---|---|---|
| Import clients, projects and time, and undo it | | Yes | Yes |
| Add missing people while importing | | | Yes |
| Send an invoice to Xero or QuickBooks, choose its contact, check for payments | | Yes | Yes |
| Connect and set up accounting | | | Yes |
| API keys and webhooks | | | Yes |

Changing accounting, keys or webhooks also needs a sign-in from the last few minutes, like the rest of access.
