package aging

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

func readCSV(t *testing.T, text string, order DateOrder) ([]ImportedRow, []string) {
	t.Helper()
	rows, warnings, err := ReadInvoicesCSV(strings.NewReader(text), order)
	if err != nil {
		t.Fatalf("ReadInvoicesCSV: %v", err)
	}
	return rows, warnings
}

func TestReadInvoicesCSV(t *testing.T) {
	rows, warnings := readCSV(t, `Invoice No,Customer,Contact,Invoice Date,Due Date,Amount,Received,Received On
INV-1,Asha Traders,98xxxxxx01,2026-03-10,2026-04-09,"1,00,000.00","1,00,000.00",2026-04-20
INV-2,Asha Traders,,2026-04-15,2026-05-15,60000,,
INV-3,Bala & Sons,,2026-02-01,,₹ 30000.50,10000,
`, DayFirst)
	if len(warnings) != 0 {
		t.Errorf("warnings: %q", warnings)
	}
	if len(rows) != 3 {
		t.Fatalf("%d rows, want 3", len(rows))
	}

	first := rows[0].Invoice
	if rows[0].Line != 2 || first.Number != "INV-1" || first.Customer != "Asha Traders" || first.Contact != "98xxxxxx01" {
		t.Errorf("row 1 = line %d, %+v", rows[0].Line, first)
	}
	if first.IssuedOn != day("2026-03-10") || first.DueOn != day("2026-04-09") || first.Amount != rupees(100000) {
		t.Errorf("row 1 dates and amount = %+v", first)
	}
	if len(first.Payments) != 1 || first.Payments[0] != (Payment{On: day("2026-04-20"), Amount: rupees(100000)}) {
		t.Errorf("row 1 payments = %+v", first.Payments)
	}
	if got := rows[1].Invoice; len(got.Payments) != 0 {
		t.Errorf("an unpaid invoice has payments: %+v", got.Payments)
	}
	third := rows[2].Invoice
	if !third.DueOn.Zero() || third.Amount != 3000050 {
		t.Errorf("row 3 = %+v, want no due date and 30000.50", third)
	}
	if len(third.Payments) != 1 || !third.Payments[0].On.Zero() || third.Payments[0].Amount != rupees(10000) {
		t.Errorf("row 3 should carry one undated payment: %+v", third.Payments)
	}
}

func TestReadInvoicesCSVHeadingsAndLayouts(t *testing.T) {
	t.Run("ledger export with title lines, a byte-order mark and a balance column", func(t *testing.T) {
		text := "\xef\xbb\xbfSharma Enterprises\nBills Receivable\n1-Apr-26 to 30-Jun-26\n\n" +
			"Bill Date,Bill No.,Party's Name,Opening Amount,Pending Amount,Due On\n" +
			"15-Apr-26,S/101,Asha Traders,\"60,000.00 Dr\",\"45,000.00 Dr\",15-May-26\n" +
			",,Total,\"60,000.00 Dr\",\"45,000.00 Dr\",\n"
		rows, warnings := readCSV(t, text, DayFirst)
		if len(rows) != 1 {
			t.Fatalf("%d rows, want 1; warnings %q", len(rows), warnings)
		}
		inv := rows[0].Invoice
		if rows[0].Line != 6 || inv.Number != "S/101" || inv.Customer != "Asha Traders" || inv.IssuedOn != day("2026-04-15") || inv.DueOn != day("2026-05-15") {
			t.Errorf("row = line %d, %+v", rows[0].Line, inv)
		}
		// Received is the opening amount less what is still pending.
		if inv.Amount != rupees(60000) || inv.Received() != rupees(15000) {
			t.Errorf("amount %s received %s, want 60000.00 and 15000.00", inv.Amount, inv.Received())
		}
		// The totals row has no bill number and is reported, not imported.
		if len(warnings) != 1 || !strings.Contains(warnings[0], "line 7: no invoice number") {
			t.Errorf("warnings = %q", warnings)
		}
	})

	t.Run("pasted from a spreadsheet, tab separated, month first", func(t *testing.T) {
		rows, warnings := readCSV(t, "SI No\tSold To\tDate\tTotal\tPaid\tPayment Date\n"+
			"0042\tDela Cruz Trading\t04/15/2026\t₱12,500.00\t5,000\t05/02/2026\n", MonthFirst)
		if len(rows) != 1 || len(warnings) != 0 {
			t.Fatalf("rows %d, warnings %q", len(rows), warnings)
		}
		inv := rows[0].Invoice
		if inv.Number != "0042" || inv.IssuedOn != day("2026-04-15") || inv.Amount != rupees(12500) ||
			inv.Payments[0] != (Payment{On: day("2026-05-02"), Amount: rupees(5000)}) {
			t.Errorf("row = %+v", inv)
		}
	})

	t.Run("semicolons", func(t *testing.T) {
		rows, _ := readCSV(t, "invoice;customer;date;amount\n7;X;2026-04-01;100\n", DayFirst)
		if len(rows) != 1 || rows[0].Invoice.Amount != rupees(100) {
			t.Errorf("rows = %+v", rows)
		}
	})

	t.Run("the same sheet read day first and month first", func(t *testing.T) {
		text := "invoice,customer,date,amount\n1,X,04/05/2026,100\n"
		dmy, _ := readCSV(t, text, DayFirst)
		mdy, _ := readCSV(t, text, MonthFirst)
		if dmy[0].Invoice.IssuedOn != day("2026-05-04") || mdy[0].Invoice.IssuedOn != day("2026-04-05") {
			t.Errorf("day first = %s, month first = %s", dmy[0].Invoice.IssuedOn, mdy[0].Invoice.IssuedOn)
		}
	})
}

func TestReadInvoicesCSVBadRowsBecomeWarnings(t *testing.T) {
	rows, warnings := readCSV(t, `invoice,customer,date,due,amount,paid,balance,paid on
1,X,2026-04-01,,100,,,
2,X,31/02/2026,,100,,,
3,X,2026-04-01,,-50,,,
4,X,2026-04-01,,100,,250,
5,X,2026-04-01,soon,100,,,
6,X,2026-04-01,,100,40,,yesterday
7,X,2026-04-01,,100,abc,,

1,X,2026-04-02,,200,-,,
,,,,,,,
8,X,2026-04-01,,100.00 Cr,,,
`, DayFirst)

	if len(rows) != 1 {
		t.Fatalf("%d rows came in, want 1: %+v", len(rows), rows)
	}
	// Invoice 1 appears twice; the later line wins.
	if rows[0].Line != 10 || rows[0].Invoice.Amount != rupees(200) || rows[0].Invoice.IssuedOn != day("2026-04-02") {
		t.Errorf("duplicate handling: line %d, %+v", rows[0].Line, rows[0].Invoice)
	}
	wantInOrder := []string{
		"line 3:", "no day 31",
		"line 4:", "negative",
		"line 5:", "more than the invoice amount",
		"line 6:", "soon",
		"line 7:", "yesterday",
		"line 8:", "abc",
		"line 10: invoice 1 also appears on line 2",
		"line 12:", "credit balance",
	}
	joined := strings.Join(warnings, "\n")
	at := 0
	for _, want := range wantInOrder {
		i := strings.Index(joined[at:], want)
		if i < 0 {
			t.Fatalf("warnings do not contain %q in order:\n%s", want, joined)
		}
		at += i
	}
	if len(warnings) != 8 {
		t.Errorf("%d warnings, want 8:\n%s", len(warnings), joined)
	}
}

func TestReadInvoicesCSVRefusesAFileWithNoHeadings(t *testing.T) {
	for name, text := range map[string]string{
		"empty":            "",
		"no heading row":   "1,X,2026-04-01,100\n2,Y,2026-04-02,200\n",
		"missing a column": "invoice,customer,date\n1,X,2026-04-01\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := ReadInvoicesCSV(strings.NewReader(text), DayFirst)
			if err == nil || !strings.Contains(err.Error(), "no heading row") {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestWriteOverdueCSV(t *testing.T) {
	b := worked(t)
	if _, err := b.Put(Invoice{Number: "=1+1", Customer: "@evil", Contact: "+91 98xxxxxx01",
		IssuedOn: day("2026-01-01"), DueOn: day("2026-01-31"), Amount: 12345}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := WriteOverdueCSV(&out, b.Overdue(asOf), b.Snapshot(asOf).Buckets); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(&out).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 5 {
		t.Fatalf("%d lines, want a heading and 4 invoices:\n%v", len(records), records)
	}
	if got := strings.Join(records[0], "|"); got != "Customer|Contact|Invoice|Invoice date|Due date|Days overdue|Aging bucket|Invoice amount|Received|Balance due" {
		t.Errorf("heading = %s", got)
	}
	if got := strings.Join(records[1], "|"); got != "Bala & Sons||B1|2026-02-01|2026-03-03|119|Over 90 days|30000.00|10000.00|20000.00" {
		t.Errorf("first row = %s", got)
	}
	if got := strings.Join(records[3], "|"); got != "Asha Traders||A2|2026-04-15|2026-05-15|46|31-60 days|60000.00|0.00|60000.00" {
		t.Errorf("third row = %s", got)
	}
	// Text a spreadsheet would run as a formula is written as plain text.
	last := records[4]
	if last[0] != "'@evil" || last[1] != "'+91 98xxxxxx01" || last[2] != "'=1+1" || last[9] != "123.45" {
		t.Errorf("formula guard: %v", last)
	}
}

func TestSampleImportsCleanlyAndTellsAStory(t *testing.T) {
	today := day("2026-12-08")
	rows, warnings := readCSV(t, SampleCSV(today), MonthFirst) // ISO dates: the order must not matter
	if len(warnings) != 0 {
		t.Fatalf("the sample has warnings: %q", warnings)
	}
	b := New()
	for _, row := range rows {
		if _, err := b.Merge(row.Invoice, today); err != nil {
			t.Fatalf("line %d: %v", row.Line, err)
		}
		for _, p := range row.Invoice.Payments {
			if p.On > today {
				t.Errorf("line %d: a sample payment is dated in the future (%s)", row.Line, p.On)
			}
		}
	}
	if len(b.Invoices) != len(sampleRows) {
		t.Fatalf("%d invoices, want %d", len(b.Invoices), len(sampleRows))
	}
	report := b.Report(today)
	if len(report.Notes) != 0 {
		t.Errorf("the sample raises notes: %q", report.Notes)
	}
	if !report.DSO.Computable || report.Snapshot.Overdue <= 0 || len(report.Trend) != 7 {
		t.Errorf("sample report: DSO computable %v, overdue %s, %d trend points", report.DSO.Computable, report.Snapshot.Overdue, len(report.Trend))
	}
	if worst := report.Customers[0].Customer; !strings.HasPrefix(worst, "Deccan Auto") {
		t.Errorf("worst offender = %s", worst)
	}
	for i, bucket := range report.Snapshot.Buckets {
		if bucket.Invoices == 0 {
			t.Errorf("the sample leaves bucket %d (%s) empty", i, bucket.Label)
		}
	}
}
