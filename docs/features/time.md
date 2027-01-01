# Time

Four things that get time logged, and checked, before it is billed: weekly approval, a Friday email about missing time, a live timer, and suggestions from a calendar. An admin turns on the ones the company wants, on the Time settings page. All of them start off.

## Why

An invoice is only as good as the time behind it. Today nobody can say that they have finished a week, a manager finds the gaps while closing the month, and meetings are remembered or lost.

It works if:

- a manager closing a month knows whether the time in it has been checked
- people hear about missing time on Friday, not three weeks later
- a meeting, or work done with the timer running, takes one click to log

## What it must do

### Weekly approval

1. A company chooses: off, warn at month end, or block closing the month. An admin also chooses the first week it applies to, which starts as the current one. Months already closed, and earlier weeks as they stand, need nothing.
2. People submit their own week from the week board, even one still to come. They can add a note, such as "On holiday from Wednesday". Time still missing never stops them.
3. A week that crosses two months has two parts, one for each month. Otherwise closing March on the 1st would wait for the first Friday in April. From Friday, one button submits both. Before that, the days of the month that is ending can be submitted alone. A part that is only a weekend, with no time in it, is never asked for. Nor is an empty week from before somebody joined, or was put on a project.
4. Managers and admins approve anybody's week. The lead of a team approves the people on it, if all the time in that week is internal, for clients their teams look after, or on projects they are on. Weeks that a lead cannot approve are left out of their list, with only a count of how many need a manager.
5. Nobody approves their own week, unless nobody else can. Then it is approved when it is submitted.
6. Sending a week back needs a reason. The person sees it on their board, whichever week they are looking at, and by email if email is on, up to three times a day for one week. They fix the time and submit again. A week approved by mistake can be sent back too, until its month is closed. Approvals keeps those from the last two weeks at hand: all of them for a manager, and for a lead the ones they approved.
7. A submitted week can still be changed. Approving it, or sending it back, fails if it has changed since the approver opened it, or if somebody else has decided meanwhile.
8. Changing an approved week sends it back for approval, and people are told so before they do it, the timer included. A change by somebody who could approve that week keeps it approved. This goes on while approval is off, so nothing slips through if it is turned on again. Time from an import, or its undoing, counts as changed by whoever did it, who is told how many of their own weeks need approving. Time from an API key counts as changed by the person whose time it is.
9. Time added or changed in a week from before the first one, once that has begun, needs approving too. Otherwise backdating would be a way round it.
10. Once a week is over, somebody who could approve it can do so even if it was never submitted, for a person who is ill or has left. The activity log says so.
11. Month end lists, for each agreement, the weeks that hold time counting in that month and are not approved. With "warn" the month can be closed anyway, and the activity log says how many there were. With "block" it cannot.
12. Only weeks with time in that agreement and month count. Somebody on holiday never holds up an invoice. As a hint, month end also names the weeks in that month that people on the agreement's projects have not submitted, in case their time is missing altogether.
13. Closing a month locks its time, as it does now, whatever the approval says. A week whose billable time is all locked is finished: nobody is asked to submit or approve it. Time added later counts in the next open month, and its week then needs approving before that one closes.
14. Turning approval off keeps what was approved, and hides it.

### Expected hours and missing time

15. A company can set the hours it expects in a week. There are none to start with. They apply to everybody who is on an active project. Any person can have their own figure, or none.
16. The board shows the hours logged against the hours expected. It compares whole weeks only, and speaks of missing time from Friday, not before.
17. On Fridays at 4 pm, anybody below their expected hours gets one email. It says how much is missing and which working days have nothing, and opens the board. It is written when it is sent.
18. It is not sent to somebody who has submitted the week, or all of it that is still open. Nor is it sent to somebody whose account is off, or who joined, or was first put on a project, that week. Where no approval is needed, the board offers "That is all this week", which does the same. If the email cannot go on the Friday, it does not go.
19. It needs email to be set up, and expected hours. It is off until an admin turns it on, and can be skipped for the next Friday, such as a bank holiday. Nobody gets one on the day that email, expected hours or the Friday email are turned on or changed.

### Live timer

20. Anybody who can log time, because they are on a project or run billing, can start and stop a timer from any page. Each person has one. It is kept on the server, so it survives a closed laptop and shows on every device. What was changed on another one is picked up before it is stopped.
21. Starting needs nothing. The project, description and whether it is billable can be filled in at any time, and are kept as they are typed. A project and description are needed to stop.
22. Stopping makes an ordinary time entry, in whole minutes, under the same rules as any other. If it cannot be saved, for example because the project is archived or its agreement has ended, the timer keeps running and says why.
23. The time goes on the day the timer was started, even if it runs past midnight.
24. A timer that has run for 10 hours or more was probably forgotten. It is never logged as it stands: the person is asked how long they worked. Nothing is logged by itself.
25. If the month has been closed meanwhile, the time counts in the next open one, as any late time does.
26. Two devices cannot stop the same timer twice. A timer can be discarded.

### Calendar suggestions

27. Each person can paste the private iCal address of their own Google or Outlook calendar. It has to begin with `https://` or `webcal://`.
28. Their meetings then show on their own board as drafts, for the last four weeks and this one, once they have started. Each can be added, changed first, or ignored. Nothing is logged until they say so. None are shown in an approved week.
29. A meeting from a series they have logged before, or with a description they have used, comes with the same project and is added in one click. Its description is always its own title, which is what the board shows. One that they logged themselves on that day, in the same words, is not suggested, even if it is private.
30. Left out: all-day events, cancelled meetings, those marked as free or away, those they declined, and anything that lasts 12 hours or more. Repeating meetings, changed or moved occurrences, and time zones are followed.
31. A meeting marked private never puts its title in the time entry by itself, because clients may be able to read descriptions. Adding one fills in the form instead.
32. Ignoring can be undone, and can cover every repeat of a meeting. Deleting an entry that came from a meeting offers the meeting again.
33. Only that person ever sees their meetings. Hoursettle does not store them: they are read when the board is opened, and held in memory for ten minutes. What is kept is a fingerprint of each one that was added or ignored. Removing the calendar forgets those that were ignored.
34. The address is a secret. It is encrypted, never sent back, never passed on to another site, and never written to a log. The page shows only which site it is on. It needs `HOURSETTLE_SECRET_KEY`. Removing it deletes it, and so does turning off the person's account, or calendar suggestions for the company.
35. The board never waits for a calendar. If one cannot be read, a line on the board says so, and the account page says when it last worked.

### Reading an address safely

36. Only `https`, on the usual port, with no name or password in the address.
37. Private, loopback, link-local, shared and reserved addresses are refused, and so are those that cloud providers use for machine details. This is checked on the address actually being connected to, every time, so neither a redirect nor a change in DNS gets round it.
38. Up to three redirects, 25 MB and 20 seconds. No proxy is used. What goes wrong is described in general terms, so the answer says nothing about the server's own network.
39. One event that makes no sense is skipped, not the whole calendar, and so are a line with more than 20 parameters and an event with more than 1,000 lines. Rules that repeat more often than daily are skipped too. Making sense of events and working out repeats each have a time limit of three seconds, and there is a limit to how many meetings are kept.

### Correcting time

40. Somebody who has been taken off a project can still correct or delete the time they logged on it. Billable time can be changed until its month is closed, and time that is not billable at any time. That covers the day, length, description and whether it is billable. They cannot log new time there, or move other time to it. Nobody can log time on an archived project, or move other time to it, but time that is on it already can still be corrected.
41. Saving an entry never changes whether it is billable, unless the person changes that or chooses another project. The form names the entry's project even if it is not one they can choose any more, and says so if the list of projects could not be loaded.
42. If something else takes the place of time that is not saved, a message offers an Undo for 10 seconds. That covers another week or person, as well as another entry or meeting. For an entry, any change counts as not saved. Undo goes back to the week and person it was typed for. If the entry has been locked, moved out of reach or deleted since, a message says so instead.
43. The board never shows one person's time under another's name. Until the time of the person chosen arrives, or if it cannot be loaded, the board has no entries and no total. The same goes for the total of a week that has not loaded yet.

## Left out

- Holidays and leave. A note on the week, or an internal project, covers it.
- Signing in to Google or Microsoft (OAuth). It needs an app registered with each, for every company that installs Hoursettle.
- Calendars on a private network, because of rule 37.
- Several approvers in a row, and approving single entries.
- Emails to approvers. The menu shows how many weeks are waiting.
- Starting a timer from a suggestion, pausing one, or stopping it automatically.
- Hiding time that is not approved from the client portal and reports. What clients see of open months is already a choice.

## How it should feel

**The board stays the same.** It is the same seven days, form and hours left. With approval on, one line below the board says where the week stands, with a single button, which stands out only from Friday. If an earlier week was sent back or never submitted, a line says so and opens it, and the menu shows how many beside Time. A week in two months counts once. Suggestions sit in their day with a calendar icon, the time, and two buttons that say what they do: "Add", and ignore. If the project is not known, "Add" fills in the form.

**Submitting** is one click when the hours are all there. When some are missing, a small dialog says how many and offers a note.

**The timer** is at the end of the bar at the top of every page. At rest it is one small button. Running, it shows the client and the time, or only the time on a phone. Stopping takes one click if the project and description are filled in, and otherwise asks for what is missing. A message then says what was added, with a link to change it. After 10 hours it shows a warning and says "Still running?". All of it works from the keyboard.

**Approvals** is a page under Work for those who can approve, with the number waiting beside its name in the menu. Each row is a person and week, with their hours and any note. Opening one shows its time, by day. "Approve" and "Send back" are on the row. Below are weeks that nobody submitted, and links to those approved lately.

**Month end** adds one note to a review: "2 weeks are not approved yet", with who and which, linked to the week. When closing is blocked the button is disabled and the note says why.

**Time settings**, for admins: approval and its first week, expected hours, people with different hours, the Friday email, and switches for the timer and calendars.

**Your calendar** is on the account page, with short steps for Google and Outlook.

**The emails** are short. "Your week is 15 hours short", what is logged, the empty days, and a button that opens the week. "Your week was sent back", who by, the reason, and the same button.

## Who can do what

| | Member | Team lead | Manager | Admin |
|---|---|---|---|---|
| Submit their own week, use the timer and their own calendar | Yes | Yes | Yes | Yes |
| Approve or send back a week | | People on their team, for clients they can see | Anybody else's | Anybody else's |
| See weeks not submitted | | The same people | Everybody's | Everybody's |
| Time settings | | | | Yes |
| See somebody else's calendar | | | | |
