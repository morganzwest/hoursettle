# Hoursettle

Works out what a client owes when their agreement is "10 hours a month, on average".

Most time trackers can total up hours. Few can handle the agreements small consultancies actually sign, where a quiet January offsets a busy February and only the difference is billed. That usually ends up in a spreadsheet. Hoursettle does the sum and shows how it got there.

**Status: early development.** The billing calculation works and is tested. There is no database, login or user interface yet. See the [build order](docs/SCOPE.md#build-order).

## How averaging works

Harbour pays for 10 hours a month.

| | Jan | Feb | Mar | Quarter |
|---|---|---|---|---|
| Used | 9 | 15 | 8 | 32 |
| Allowed | 10 | 10 | 10 | 30 |
| Variance | -1 | +5 | -2 | **+2** |

The same hours lead to different bills, depending on two settings in the agreement:

| Averaged over | Unused hours | Billed |
|---|---|---|
| 1 month | Expire | 5 hours |
| 1 month | Carry forward | 4 hours |
| 3 months | Expire | 2 hours |

The averaging window can be 1 to 12 months. Unused hours can expire, or carry forward with or without a cap. Pay as you go, fixed retainers and rollover hours are settings of the same calculation.

It also handles agreements that start or end partway through a month, terms that change partway through a window, and time logged after a month has been closed.

## Try it

You need the Go version in [go.mod](go.mod) or later.

```sh
git clone https://github.com/morganzwest/hoursettle.git
cd hoursettle
go test ./...
go run ./cmd/hoursettle
```

The server only answers `http://localhost:8080/healthz` for now. The interesting part is [`internal/billing`](internal/billing), and its [tests](internal/billing/settle_test.go) cover the test cases in the [scope](docs/SCOPE.md).

## Licence

[MIT](LICENSE)
