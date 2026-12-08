# DSO &amp; Receivables Aging Tracker

Import your sales invoices and see where your cash is stuck: days sales outstanding, every
unpaid balance aged into buckets, the customers holding most of the overdue money, whether
it is getting better or worse — and the overdue list exported for collections.

One Go binary, standard library only. It serves a small web interface on the loopback address
and keeps everything in one JSON file on your own machine. It makes **no outbound network call
of any kind**.

Explainer: <https://sreenivas-sadhu-prabhakara.github.io/dso-receivables-aging-tracker/>

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free tools for
micro and small businesses in India and the Philippines.

## What it does

- **Days sales outstanding, two ways.** The simple ratio (what you are owed ÷ what you invoiced
  in the window × days in the window) and the month-by-month count-back, each shown with every
  piece of its sum so you can check it by hand.
- **The part of DSO you did not choose.** Best-possible DSO — what you would see if everyone paid
  exactly on the due date — against the actual figure, so your own credit terms are separated from
  late payment.
- **An aging schedule.** Not yet due, 1–30, 31–60, 61–90, over 90, or whatever bands you set, with
  amounts, invoice counts and shares.
- **Worst-offender customers.** Ranked by overdue amount with a running share down the list, the
  weighted age of each customer's overdue money, and their paying habit — over invoices already
  settled, how many days after the due date the money actually came.
- **The trend.** The book as it stood at each of the last month-ends, and the movement stated
  plainly: customers are taking so many days longer, or so many days less.
- **The collections export.** Every overdue invoice as a CSV, grouped by customer in worst-first
  order with each customer's oldest invoice first — the order to work the phone in.
- **Any past date.** Every figure can be asked for an earlier day: what did the book look like at
  the end of last quarter.

## Who it's for

Owner-operators and bookkeepers at small businesses in India and the Philippines that sell on
credit — traders, distributors, job-work and machining shops, printers, contractors, agencies,
wholesalers. The ones whose accounting software either produces no aging report or produces one
nobody can read, and whose current answer is a spreadsheet rebuilt by hand every month.

## The named rules it implements

**None, and that is deliberate.** DSO, aging buckets and the count-back method are management
accounting conventions in ordinary use, not rules set by any authority in India or the
Philippines. No section number, form number or rate is cited anywhere in this tool, because none
applies. Every convention is instead a figure you set:

| Convention | What ships | Where it comes from |
|---|---|---|
| Aging bands | 30 / 60 / 90 days | Ordinary practice. One to six edges, any days you like. |
| DSO window | 90 days | Ordinary practice — a quarter. Anything from 7 to 730 days. |
| Default credit period | 30 days | Used only when an imported invoice carries no due date. |
| Trend look-back | 6 month-ends | Ordinary practice. Up to 36. |
| Overdue from | the day after the due date | An invoice is payable through the whole of its due date. |
| Count-back | whole months, last pro-rated | The usual exhaustion method — the method, not a setting. |

If a lender, buyer or auditor has told you to report receivables on a particular basis, **check
their current rules** and set their bands and window here; the arithmetic follows whatever you set.

## Money

Every amount is an **integer number of paise or centavos** from the moment it is read to the moment
it is printed — in the import, the arithmetic, the data file and the interface. No currency value
passes through a binary float anywhere. Ratios (DSO, weighted ages) are held in tenths of a day,
so `675` is exactly 67.5 days. Output is grouped the way the currency is read: `1,23,456.78` for
rupees, `123,456.78` for pesos.

## Install and run

Go 1.25 or later. Nothing outside the standard library.

```sh
# build it once, then run the binary anywhere
go build -o dso-receivables-aging-tracker .
./dso-receivables-aging-tracker

# or run it straight from the source directory
go run .

# choose a different port or data file
./dso-receivables-aging-tracker -addr 127.0.0.1:8217 -data ~/receivables.json

# run the tests
go test ./...
```

Then open <http://127.0.0.1:8080/>. Under **Data &amp; settings** there is a sample book of invented
invoices you can download and import to see the whole thing working before any real figures go in.

### Importing from your spreadsheet

One CSV. Headings are read as your sheet writes them — `Invoice No`, `Bill No`, `Voucher No`,
`Customer`, `Party`, `Buyer`, `Invoice Date`, `Due Date`, `Amount`, `Invoice Value`, `Received`,
`Paid`, `Balance`, `Outstanding` and other common spellings, in any column order. Give either the
amount received or the balance left and the other is worked out.

Amounts are read as ledgers write them: `₹ 1,23,456.78`, `PHP 1,234.5`, `1,234.00 Dr`. A credit
balance or a negative is refused rather than guessed at. Dates are read as `2026-04-01`,
`1-Apr-2026`, `1 April 2026` and `01/04/2026` — and because the last is genuinely ambiguous (India
writes the day first, the Philippines usually the month) **you say which** at import time.

Re-importing the same sheet works: when an invoice's received total has gone up, the increase is
recorded as a new payment and the earlier payments keep their dates. A row that cannot be read is
reported by line number and skipped; in *replace* mode a file with nothing usable in it leaves the
book exactly as it was.

## Where your data lives

One JSON file at the path given by `-data`, printed at startup and shown in the interface. Written
with owner-only permissions, and atomically — to a temporary file in the same directory, then
renamed — so an interrupted write cannot corrupt what you had. Back it up by copying that one file.

The interface is embedded in the binary, the tool binds to loopback, it refuses a request that
reached it under any name but this machine's own, it refuses a write that did not come from its own
page, and it makes no outbound request of any kind: no account, no telemetry, no update check, no
third-party script or font, no connection to any accounting system, bank or portal.

## Scope and accuracy — what it does NOT do

- **It is not your ledger.** No tax working of any kind (no GST, no VAT, no withholding), no credit
  notes, no advances, no foreign currency, no interest on late payment, no dunning letters, no bank
  reconciliation, no posting to anybody's accounts.
- **It knows only what you gave it.** An invoice you did not add cannot appear, a payment you did
  not record keeps ageing, and a date typed wrongly stays wrong. Reconcile against your own books
  before you send anybody a figure.
- **It will not invent a DSO.** With nothing invoiced in the window there is no sales figure to
  divide by, and the tool says so rather than showing a number.
- **It warns where your data makes a figure soft.** If nothing in the book has ever been settled —
  which is what happens when you import an outstanding-only report — sales are understated and DSO
  reads far too high, and the tool says so on the page. It does the same when the book starts inside
  the DSO window, and when payments have no date.
- **It is a management view, not a statement of account**, and not advice of any kind.

## Tests

```sh
go vet ./...
go test ./...
```

The aging, DSO, count-back, customer ranking, trend, money parsing, date parsing and CSV
import/export logic all live in `internal/aging/` as pure functions with table-driven tests. The
store's atomic write and reload has its own tests.

## Licence

MIT. See [LICENSE](LICENSE).
