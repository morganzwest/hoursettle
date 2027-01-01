# Forecasts, alerts, other terms and prepaid hours

Hoursettle already says what an agreement has used. This is about what happens next: where it is heading, who hears about it, whether its terms still suit, and clients who buy their hours up front.

## Why

An averaged agreement only shows that it is over once the quarter has ended and the bill is due. By then nobody can do anything about it. And when a client asks whether they are on the right terms, the answer is a guess or an evening with a spreadsheet.

It works if:

- going over is a conversation in week six, not a surprise in week thirteen
- the person who looks after a client hears before the client does
- a change of terms can be argued from the client's own hours
- a client who buys 50 hours at a time needs no spreadsheet either

## What it must do

### Hours forecast

1. An agreement with a monthly allowance says where its current period will end at the pace so far: "At this pace, about 6 hours over by the end of June."
2. The pace is the time worked in this period up to yesterday, spread over its working days (Monday to Friday). The rest of the period is filled at that pace, unless more than that is already logged. Time worked before the period, which counts in it only because its month was closed, is added once and is not part of the pace.
3. The filled-in hours go through the same calculation as month end, so averaging, hours carried in, part months, changed terms and end dates all count. There is no second set of sums.
4. There is no forecast until a quarter of the period's working days have gone, or 15 of them if that is sooner, and somebody has worked on at least three days. Before that it says "Too early to say. Look again from 22 April", and after it "Too little work so far to say".
5. A forecast is rounded to whole hours and says "about". It is one of: over, on target, hours to spare, or already over, with what it comes to in all by the end. The agreement's page adds what it rests on: "From 24 hours in 43 working days." It does not know about bank holidays or leave.
   **Extra hours that the client agreed to are not over.** Until they are used up it says how many of them will be, and after that how far past both it is heading.
6. People who see money also see roughly what would be billed. Nobody else is sent it.
7. A client that is not over yet, but is heading at least an hour over, is flagged "Heading over" on dashboards. It takes the place of "Nearly used".
8. Clients do not see forecasts, in the portal or in an email. One is a reason to talk to them, not a figure to publish.

| Example: 10 hours a month, averaged April to June 2026, seen on 1 June | |
|---|---|
| Working days | 43 gone of 65 |
| Used | 8:30 in April and 15:30 in May, so 24 |
| At that pace | 24 × 65 ÷ 43 = 36:17, so about 6 hours over |

### Alerts

9. An alert goes out when 75%, 90% and 100% of an agreement's hours are used. For averaged hours that is of the whole period, with hours carried in. Nothing is sent about an allowance of no hours.
10. **Staff** alerts go to whoever looks after the client, on every team. If nobody does, they go to managers and admins, so that a small firm with no teams hears too. They work as soon as email is set up, and an admin can turn them off.
11. **Client** alerts go to the client's contact. They are off until an admin turns them on, and a manager can pause them for a client. They are paused by themselves if an API key changes the contact's email address, until a manager has looked at it.
12. Each threshold is sent once in a period to each of the two. A period is a run of months that are averaged, or a top-up. Extra hours that the client agrees to are added to what there is to use, and start the count again. Agreeing to them sends nothing by itself. Taking time out and putting it back does not send it again. If several are passed at once, or before the last one could go out, only the highest is sent.
13. Only time sends an alert. Time dated ahead has not been used yet, so it sends one only when its day comes. Changing the terms, the hours of a month or the end date, and voiding or removing a top-up, never do. A threshold passed that way is left out, and so is what a later top-up has to pay off when it begins.
14. A staff alert waits 15 minutes, so that logging a week in one go sends one email, and a slip can be put right first. Staff also hear about time logged late, until the period it counts in is closed. **Time from a file or an API key is different:** it may be a year of old time at once, so it sends alerts only about the period that is running now, and at most the highest one.
15. A client alert leaves one whole working day after it is noticed: one noticed on Tuesday goes on Thursday, between 9 am and 6 pm. It goes only if it is still true when it is sent. If the period ends first, it does not go.
16. Until then the dashboard and the client's page say who will be emailed, about what and when. A manager can stop it, and so can whoever looks after the client, until it has been sent. One that is held up because email is not working can be stopped too. The staff alert says when the client will be told.
17. Nobody gets a pile. Thresholds passed while alerts were off, paused, or had nobody to go to are left out for good. So are those already passed when this version is installed.
18. Alerts hold hours and never money, whoever they are for. The subject names the agreement, because a client can have several: "Support: 90% of your hours used". At 100% it is "Support: all 30 hours used", or how far over it is, and the email says in a sentence what happens to more time.
19. A client whose portal is on is sent alerts only if the portal shows hours left and months that are still open. Otherwise the email would tell them what they are not shown. That choice holds while the portal is off too, once somebody has made it for the client. The client's page says when this is why, and the Email page says how many clients it is.
20. A fixed price with an estimate sends staff alerts about the estimate. The client is never sent those.
21. Sent alerts are in the list on the Email page, with everything else that was sent.

### Trying other terms

22. From an agreement with monthly terms, anyone who may see its money can replay its finished months under other terms: type, hours, fee, rate, averaging period, and what happens to extra and unused hours.
23. Both sides, the terms as agreed and the other terms, come from the same calculation, over the same months and the same hours. Both start with nothing carried in, and both leave out hours set by hand for one month and extra hours agreed for one period, which only fix a price. Terms that changed during that time count as they changed.
24. A replay starts at the agreement's first month, or at the start of any later period, up to 36 months back. At first it covers the last year or so. Months that are not finished are left out.
25. Both sides are settled on the last day, even if that is partway through a period. Otherwise the one with the longer period would look cheaper just because its bill had not come yet. The page says when that happened. Unused hours that would carry on into the months after are shown as such, not as expired.
26. For each side it shows fees, extra hours billed and their price, the total before tax, and the price of each hour worked. Then the difference in one sentence, and the months one by one.
27. The sentence compares the other terms with what the client was charged. If that is not what the agreed terms come to, because time was waived, or hours were set by hand, carried in or agreed at another price, the page shows both and says so. Months that are not closed yet count as the agreed terms have them, and it says which. Discounts on the invoices are left out, as they may be for something else: it says how much they were, and then does not say what the client would have paid.
28. With fewer than three months it says that this is little to go on.
29. Shortcuts fill in likely terms: averaging over a quarter, and, where extra hours cost more than agreed ones, an allowance that matches what they typically use at the same price per hour.
30. Nothing changes until a manager decides. If only the fee, hours or rate differ, "Use these terms" opens the usual form, filled in with them. Beside each figure that differs from the one in force on the date chosen, it says what it replaces. The rest lasts for a whole agreement, so for that it offers a new agreement, filled in. Adding it ends the old one the day before and moves its projects, in one step, so that nobody is charged two fees. The dialog says what the old one then settles, with the time so far. Time dated before the new one starts still belongs to the old one, whenever it is logged, changed or imported. An agreement is replaced once, and has to end before the next one starts. The next one can start on the day after a closed month, if that month settles the same way and nothing was logged for it after it was closed. It cannot start before time that is already logged. A request for extra hours that is waiting for an answer is withdrawn if its period is cut short. While the new one is unused, no extra hours have been asked for on it, and nothing has taken over from it, it can be deleted, with the draft invoice for its first hours if it is prepaid. Once those hours have been invoiced it stays on record. A project that is put on the old one goes on the new one instead. The old one then carries on as before, with its projects.

### Prepaid hours

31. A new type of agreement, "Prepaid hours", has no monthly fee and no month end. A client buys a block of hours, and time uses it up. Time counts as soon as it is logged. Weekly approval applies to its weeks as to any other, but has no closing to hold up. A client is not asked to agree to extra hours: buying more is how they agree.
32. Adding the agreement adds the first block and drafts its invoice. "Top up" does the same for the next. The line on the invoice says how many hours, for what, and when to use them by, which is the end of the agreement if that comes first. If the end date changes, drafts follow. If somebody else has just topped it up, it says so rather than doing it twice.
33. A price of nothing drafts no invoice. That is for hours already paid for before Hoursettle, and for hours given away.
34. Hours count from the date of the top-up, not from when it is paid. Work should not stop while an invoice is paid. The list of top-ups shows which are unpaid. It makes no difference whether the invoice is paid online, by bank transfer, or marked as unpaid again after a refund: only voiding it takes the hours back.
35. **When a block runs out, nobody is stopped from logging time.** What was done has to be recorded. The agreement shows how far over it is, and the next top-up pays that off first. Nothing is ever billed by the hour. The same goes for time that is imported, even if it is from before the day that is marked as already billed: what was billed were the hours that it uses up.
36. **Hours last until they are used, unless a time limit is chosen** for a block: 3, 6, 12 or 24 months. Three months from 31 August end on 30 November. They can be used up to and including the last day. Whatever is left then has expired, and nothing is billed or refunded.
37. Hours that expire first are used first. The date somebody did the work decides which block it comes from, not the date they logged it, so logging late never costs a client hours. Time dated ahead counts at once, except in alerts.
38. **Voiding a top-up's invoice takes its hours back.** If it is in Xero or QuickBooks, it is voided there first, and if that does not work, the hours stay. Time already logged stays, so the agreement may show as over. To correct an invoice, void it and top up again from the same date. The confirmation says this. It cannot be drafted again the way a month can, as that would charge for hours that are gone.
39. A top-up whose invoice is still a draft, or that has none, can be removed. The draft goes with it. A top-up always has an invoice of its own: it is never combined with other charges, because it has to be possible to void one and not the other. **A discount or an extra line on its draft changes what is paid, never the hours.**
40. How full it is counts from the latest top-up: the hours left at that moment and the hours added, against those used since. Hours that have expired no longer count as there to use. That is the same on the bar, in alerts and in the portal.
41. The agreement shows its hours left, each top-up with what is left of it and its invoice, and for each month what was added, used, expired and left.
42. The forecast says when the hours run out at the pace of the last 12 weeks, "At this pace, they last until about 14 May", or how many will expire unused. It needs ten working days and work on three of them.
43. Alerts work as in 9 to 21. Any top-up starts a new period. Hours that are about to expire flag the client as "Ending soon" 60 days before, and send one staff alert 30 days before. Telling the client is left to staff, and so are alerts once some of the hours have expired, because the figures then need explaining.
44. When the agreement ends, hours that are left expire. A top-up can be added after that only from a date before the end, to correct an invoice or to be paid for hours that went over. Setting an end date says how many hours are left or over.
45. In the portal, a client who can see hours left sees them, and when they expire. If open months are hidden, work is counted to the end of last month. Hours that have expired since are gone all the same.
46. Reports list prepaid hours apart from monthly agreements: added, used, expired and left, and their price before any discount. On the Profit page a top-up counts in the month its invoice was issued, and the work in the months it was done, as for a fixed price. The page says when those are not the same.

### Agreements that were already running

47. An agreement can be older than Hoursettle. If it starts in an earlier month, the form asks for the **first month to invoice here**. The months before it were invoiced somewhere else, so nothing is charged for them.
48. Their hours still count. If averaging runs from January to March and March is the first month invoiced here, the time of January and February is part of what March settles. So that time can be logged or imported as billable, and it is not charged by itself. Time that is imported as already billed counts too, whether the first month is chosen before or after. It follows its project: if that gets an agreement later, moves to another one, or has its agreement replaced from an earlier date, time that counted nowhere counts towards the agreement that covers its day. Time that counts already stays where it is, unless its agreement lets go of it by being deleted, replaced from an earlier date, or invoiced here from an earlier month: then the one its project has now takes it over. If the choice of month changes, so does what counts, until somebody changes an entry by hand. Once a month has been closed, nothing more is counted by itself until the first month is reopened.
49. Those months need no closing. Closing the first month invoiced here closes them too, and the invoice has the fee of that month only. A period that ended before it was settled elsewhere, so hours over in it are not charged. Unused ones carry on if the agreement carries them, which is another reason to bring the old time in. A month without any time counts as unused, so month end names those that make a difference, says whether to this charge or a later one, and links to Import. If the old time cannot be had, start the agreement in the first month invoiced here instead, and add the hours that were left to that month. What needs approval, and the time listed at month end, take in every month that is settled together. Reopening the first month invoiced here opens the ones before it as well. While they are closed, time dated in them can only be logged as not billable, or it would be charged for in a later month.
50. It can be changed from the agreement's menu until a month has been closed. An agreement that has an end can be left out altogether, if all of it was invoiced already. Time that was logged late, while its month was closed for a while, goes back to that month if it was invoiced elsewhere. If that takes in the whole of a period that the client was asked to agree extra hours for, the request is withdrawn. An agreement that takes over from another keeps its first month. The one exception is an agreement that had ended by then, and was all invoiced already: that says nothing about the rest of the month it ended in. Month end and Import point to it when they come across months that look as if they were invoiced already.
51. Reports leave those months out, because what they earned is not known here. The Profit page says how many there are, as their cost is counted, and so do the Excel files. No alerts go out about a period that was settled elsewhere. Trying other terms counts those months as the agreed terms have them, and says so. In the portal, they count as closed.

## Left out

- Stopping people from logging time when hours run out.
- Topping up by itself. Buying more is the client's decision.
- Refunds for unused hours, and moving hours between agreements.
- Replaying prepaid hours and fixed prices. One has no months, and the other has one price.
- Choosing other thresholds, or alerts for each person. Three that everybody knows are easier to trust.
- Forecasts from earlier periods or seasons. One period's pace can be explained in a sentence.

## How it should feel

**A forecast** is one quiet line under the hours bar, wherever staff see the bar: a member's week, the client's page, the agreement. It is orange only when it is heading over.

**An alert** can be read from the subject alone: "Harbour, Support: 90% of hours used". Below: hours used and left, when the period ends and how many working days that leaves, the forecast if there is one, and a button to the client. A client's says how their hours stand and invites a reply. It has a button only if they can sign in and see their hours, and does not mention Hoursettle.

**Setting alerts up** (Settings, Email): a card "Hours alerts" beside the reminders, with two switches, for your team and for clients, and a sentence of the company's own to add for clients. A client's switch is in "Edit client", like the one for reminders.

**Trying other terms** is a page of its own, opened from the agreement. The form is on the left and the answer on the right, and the answer changes as the form does. The first thing to read is one sentence: "Harbour would have paid £340.00 less."

**Prepaid hours** have a page that opens with the hours left in large type, the forecast, and "Top up". The dialog is filled in from the last top-up, so the usual one is two clicks.

## Who can do what

| | Member | On a client's team | On a team that sees money | Manager | Admin |
|---|---|---|---|---|---|
| See forecasts and prepaid hours left | On their projects | Yes | Yes | Yes | Yes |
| Get staff alerts | | If they look after the client | If they look after the client | If nobody does | If nobody does |
| See top-ups and prices, try other terms | | | Yes | Yes | Yes |
| Stop one alert to a client | | If they look after the client | If they look after the client | Yes | Yes |
| Top up, change terms, pause a client's alerts | | | | Yes | Yes |
| Turn alerts on and off | | | | | Yes |
