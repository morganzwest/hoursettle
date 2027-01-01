# API and webhooks

Other programs can use Hoursettle in two ways. With an **API key** they ask it things and change them. With a **webhook** they are told when something happens. An admin sets up both under **Settings**, **Connections**.

## API

### Keys

Make a key under **Settings**, **Connections**, **API keys**. Choose what it may do, and give it a last day if it is only needed for a while. The key is shown once. Keep it where you keep passwords, never in a web page or a repository.

| A key can be given | To see | To see and change |
|---|---|---|
| Clients and projects | Clients, projects | Adding and changing both |
| Time | Time, and people's names | Logging, changing and deleting it |
| Agreements and invoices | Both, and how clients pay | Marking invoices as paid, not paid or void |

Without the last one, a key never receives an amount, a rate or an agreement. A program that logs time usually needs to see clients and projects too, to find the numbers of projects. No key can change where invoices are sent, what a project is billed under, or anything about people, signing in, settings or other keys.

### Requests

Everything is under `/v1` at the address of your Hoursettle. Send the key with each request:

```sh
curl https://hours.example.com/v1/clients -H "Authorization: Bearer hsk_…"
```

- Bodies and replies are JSON. A list comes inside an object, such as `{"clients": […]}`.
- Money is in whole pence, time in whole minutes, dates are `2026-03-31` and months are `2026-03`.
- Adding something answers with its number: `{"id": 12}`. Changing something answers 204, with nothing in it.
- `PATCH` changes only the fields you send. A field or a filter that Hoursettle does not know is refused, so a mistake is noticed.
- More fields may be added to replies. None will be taken away or change their meaning.

| Request | What it does |
|---|---|
| `GET /v1/clients` | Every client |
| `GET /v1/clients/{id}` | One client |
| `POST /v1/clients` | Adds one: `name`, and if you like `contactName`, `contactEmail`, `address`. Invoices go to `contactEmail` until a person enters another address. |
| `PATCH /v1/clients/{id}` | Changes those, or `active`. If the client has no email address yet, a person has to enter the first one. If you change it, invoices still go to the old one, until a person changes that, and alerts about hours to the client are paused until a person turns them on again. |
| `GET /v1/projects` | Every project |
| `GET /v1/projects/{id}` | One project |
| `POST /v1/projects` | Adds one: `name`, and if you like `clientId` and `peopleIds`. A person chooses what it is billed under. |
| `PATCH /v1/projects/{id}` | Changes `name`, `clientId`, `peopleIds` or `active`. Only internal work can be given a client, and it then stays with that client. |
| `GET /v1/people` | The numbers and names of people |
| `GET /v1/time?from=2026-03-01&to=2026-03-31` | Time worked between two days, up to a year apart. Narrow it with `personId`, `projectId` or `clientId`. |
| `POST /v1/time` | Logs time: `personId`, `projectId`, `date`, `minutes`, `description`, and if you like `billable` |
| `PATCH /v1/time/{id}` | Changes any of those except `personId` |
| `DELETE /v1/time/{id}` | Deletes it |
| `GET /v1/agreements` | Every agreement, with its terms |
| `GET /v1/invoices` | Every invoice, without its lines. Narrow it with `status` (`draft`, `issued`, `paid` or `void`) or `clientId`. |
| `GET /v1/invoices/{id}` | One invoice, with its lines and what it is for |
| `PUT /v1/invoices/{id}/status` | Marks it: `{"status": "paid"}`, `issued` for not paid, or `void`. If it is that already, nothing happens. |

Time logged with a key follows the same rules as time a person logs. Members have to be on the project, except to change time that is on it already. An archived project takes no new time, and no time from another project: both are refused with 409. Time that is on it already can still be changed. If the month is closed, it counts in the next open one. Look at `countsIn`. If an agreement has been replaced by another, time from before that is billed under the old one. If a company approves weeks, time that changes in an approved week sends it back for approval, as it does when the person changes it.

Alerts about hours are sent for time from a key too, but only about the period an agreement is in now. Old time does not send one for each period that is over.

### Replies

One of each, as `GET` sends them. A field with nothing in it is `null` or `""`.

A client. The last three are only there for a key that may see agreements and invoices. `paymentDays` is `null` for the company's usual.

```json
{
  "id": 4, "name": "Alder and Finch", "contactName": "Rosa Finch", "contactEmail": "rosa@alder.example",
  "address": "9 Court Street\nYork", "active": true,
  "reference": "PO-1182", "invoiceEmail": "", "paymentDays": null
}
```

A project. `clientId` is `null` for internal work. `agreementId` is what it is billed under, for a key that may see agreements. Without that, `billable` still says whether time on it can be billed.

```json
{ "id": 2, "name": "Website", "clientId": 4, "billable": true, "active": true, "peopleIds": [3, 4], "agreementId": 5 }
```

A person. Somebody who has left has `active` as `false`.

```json
{ "id": 2, "name": "Grace Holt", "active": true }
```

Time. `countsIn` is the month it is billed in. `locked` means that month is closed, so the entry cannot be changed.

```json
{
  "id": 29, "personId": 3, "projectId": 2, "clientId": 4, "date": "2026-12-28", "countsIn": "2026-12",
  "minutes": 45, "description": "Checked the backups", "billable": true, "locked": false
}
```

An agreement. `kind` is `payg`, `retainer`, `monthly`, `rollover`, `averaged`, `fixed` or `prepaid`. `lastClosedMonth` is `null` if none is. `invoicedFromMonth` is the first month invoiced here, for one that was running before, or `null`. `fixedFeePence` is only for `fixed`. `terms` are its figures from a date onwards.

```json
{
  "id": 5, "clientId": 4, "name": "Care plan", "kind": "monthly", "start": "2026-07-01", "end": null,
  "lastClosedMonth": "2026-11", "invoicedFromMonth": null, "fixedFeePence": null,
  "terms": [{ "from": "2026-07-01", "monthlyFeePence": 76000, "allowanceMinutes": 480, "overageRatePence": 9500 }],
  "prepaid": null
}
```

One with prepaid hours has no months to close and no terms, so `lastClosedMonth` is `null` and `terms` is empty. Instead, `prepaid` says how its hours stand today. `leftMinutes` is below zero if they have gone over. Each top-up has the last day to use it, or `null` for no limit. `invoiceId` is `null` if there was nothing to pay. A top-up whose invoice is void is left out, as its hours were taken back.

```json
{
  "id": 9, "clientId": 7, "name": "Support hours", "kind": "prepaid", "start": "2026-10-01", "end": null,
  "lastClosedMonth": null, "invoicedFromMonth": null, "fixedFeePence": null, "terms": [],
  "prepaid": {
    "leftMinutes": 1230,
    "topUps": [{ "from": "2026-10-01", "until": "2027-09-30", "minutes": 3000, "leftMinutes": 1230, "pricePence": 400000, "invoiceId": 31 }]
  }
}
```

An invoice. `number`, `issuedOn` and `dueOn` are `null` for a draft, and `paidOn` until it is paid. A rate of 2000 is 20%. `for` and `lines` are only there when you ask for one invoice. `month` is `null` for a fixed price or prepaid hours. For prepaid hours, `topUpMinutes` beside it says how many, and marking the invoice as `void` takes them back. In `lines`, a line with an amount below zero is a discount.

```json
{
  "id": 12, "number": 112, "status": "issued", "clientId": 5, "clientName": "Brightwater",
  "for": [{ "agreementId": 6, "month": "2026-10" }],
  "issuedOn": "2026-11-01", "dueOn": "2026-12-01", "paidOn": null, "reference": "",
  "lines": [{ "description": "Monthly fee, October 2026", "amountPence": 42000 }],
  "subtotalPence": 42000, "taxRateBasisPoints": 2000, "taxPence": 8400, "totalPence": 50400
}
```

Everything a key changes is in the activity log, under the name of the key.

### When it does not work

The reply is `{"error": "…"}`, with a message for a person to read.

| Status | Means |
|---|---|
| 400, 422 | Something in the request is missing or wrong. |
| 401 | There is no key, it was deleted, or its last day has passed. |
| 403 | The key is not allowed to do that. |
| 404 | There is nothing there. |
| 409 | It cannot be done as things stand, such as changing time in a closed month. |
| 429 | More than 300 requests in a minute. Wait as long as `Retry-After` says. |

## Webhooks

Add an address under **Settings**, **Connections**, **Webhooks**, and choose what to tell it about. It has to start with `https://` and be on the public internet.

Hoursettle sends a `POST` like this:

```json
{
  "id": "msg_2KWPBGLLLEXAMPLEKEY",
  "type": "invoice.paid",
  "timestamp": "2026-03-31T09:30:00Z",
  "data": { "invoiceId": 41 }
}
```

It says what happened and to which record, and nothing else. For the details, ask the API with a key.

| `type` | `data` |
|---|---|
| `client.added`, `client.changed` | `clientId` |
| `project.added`, `project.changed` | `projectId` |
| `month.closed`, `month.reopened` | `agreementId`, `month` |
| `invoice.issued`, `invoice.paid`, `invoice.unpaid`, `invoice.voided` | `invoiceId` |
| `test` | Nothing. It is sent when you choose **Send a test**. |

### Check that it is from Hoursettle

Anyone can send something to your address, so check the signature before you believe a message. Messages are signed as [Standard Webhooks](https://www.standardwebhooks.com) describes, and its libraries can check them for you. Give them the signing secret, which starts with `whsec_`.

To do it yourself:

1. Join the `webhook-id` header, the `webhook-timestamp` header and the body exactly as it arrived, with a full stop between each.
2. Work out the HMAC-SHA256 of that. The key is the secret without `whsec_`, decoded from base64.
3. Encode the result as base64, put `v1,` in front, and compare it with the `webhook-signature` header in constant time.
4. Refuse a message whose timestamp, in seconds, is more than five minutes from now.

### Answer it

- Answer with any status from 200 to 299 within ten seconds, and do slow work afterwards. Hoursettle does not read the answer or follow redirects.
- Anything else is tried again after 1 minute, 5 minutes, 30 minutes, 2 hours, 6 hours and 12 hours.
- A message can arrive twice, or after a later one. Remember each `webhook-id`, and ask the API how things stand now.
- The last 30 days of messages are listed for each address, with what came back. Any of them can be sent again, and one that waits for its next try can be tried now.
