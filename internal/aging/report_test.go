package aging

import (
	"strings"
	"testing"
	"time"
)

func day(text string) Date {
	d, err := ParseDate(text, DayFirst)
	if err != nil || d.Zero() {
		panic("bad test date " + text)
	}
	return d
}

func rupees(n int64) Money { return Money(n * 100) }

// worked is the book every figure in the README's worked example comes from.
// The expected values in these tests were worked out by hand, not copied from
// the program's output.
//
//	as of 30 Jun 2026, buckets 30/60/90, DSO window 90 days (2 Apr - 30 Jun)
//
//	A1 Asha    10 Mar  due  9 Apr  1,00,000  paid in full 20 Apr (11 days late)
//	A2 Asha    15 Apr  due 15 May    60,000  unpaid          46 days overdue
//	A3 Asha    10 Jun  due 10 Jul    40,000  unpaid          not yet due
//	B1 Bala     1 Feb  due  3 Mar    30,000  10,000 on 20 Mar 119 days overdue on 20,000
//	B2 Bala    20 May  due 19 Jun    50,000  unpaid          11 days overdue
//	C1 Chitra   5 May  due  4 Jun    80,000  paid in full 1 Jun (3 days early)
//	C2 Chitra  25 Jun  due 25 Jul    25,000  unpaid          not yet due
//	F1 Chitra   5 Jul                99,000  raised after the day asked about
func worked(t *testing.T) *Book {
	t.Helper()
	b := New()
	b.Settings.TrendMonths = 3
	for _, inv := range []Invoice{
		{Number: "A1", Customer: "Asha Traders", Contact: "Asha", IssuedOn: day("2026-03-10"), DueOn: day("2026-04-09"), Amount: rupees(100000),
			Payments: []Payment{{On: day("2026-04-20"), Amount: rupees(100000)}}},
		{Number: "A2", Customer: "Asha Traders", IssuedOn: day("2026-04-15"), DueOn: day("2026-05-15"), Amount: rupees(60000)},
		{Number: "A3", Customer: "asha  traders", IssuedOn: day("2026-06-10"), DueOn: day("2026-07-10"), Amount: rupees(40000)},
		{Number: "B1", Customer: "Bala & Sons", IssuedOn: day("2026-02-01"), DueOn: day("2026-03-03"), Amount: rupees(30000),
			Payments: []Payment{{On: day("2026-03-20"), Amount: rupees(10000)}}},
		{Number: "B2", Customer: "Bala & Sons", IssuedOn: day("2026-05-20"), DueOn: day("2026-06-19"), Amount: rupees(50000)},
		{Number: "C1", Customer: "Chitra Stores", IssuedOn: day("2026-05-05"), DueOn: day("2026-06-04"), Amount: rupees(80000),
			Payments: []Payment{{On: day("2026-06-01"), Amount: rupees(80000)}}},
		{Number: "C2", Customer: "Chitra Stores", IssuedOn: day("2026-06-25"), DueOn: day("2026-07-25"), Amount: rupees(25000)},
		{Number: "F1", Customer: "Chitra Stores", IssuedOn: day("2026-07-05"), DueOn: day("2026-08-04"), Amount: rupees(99000)},
	} {
		if _, err := b.Put(inv); err != nil {
			t.Fatalf("Put(%s): %v", inv.Number, err)
		}
	}
	return b
}

var asOf = NewDate(2026, time.June, 30)

func TestSnapshotWorkedExample(t *testing.T) {
	s := worked(t).Snapshot(asOf)

	if s.Outstanding != rupees(195000) {
		t.Errorf("outstanding = %s, want 195000.00", s.Outstanding)
	}
	if s.Overdue != rupees(130000) {
		t.Errorf("overdue = %s, want 130000.00", s.Overdue)
	}
	if s.NotYetDue != rupees(65000) {
		t.Errorf("not yet due = %s, want 65000.00", s.NotYetDue)
	}
	if s.OverdueShareBP != 6667 {
		t.Errorf("overdue share = %d bp, want 6667", s.OverdueShareBP)
	}
	if s.OpenInvoices != 5 || s.OverdueInvoices != 3 {
		t.Errorf("open/overdue invoices = %d/%d, want 5/3", s.OpenInvoices, s.OverdueInvoices)
	}
	if s.OldestDays != 119 {
		t.Errorf("oldest = %d days, want 119", s.OldestDays)
	}

	want := []struct {
		label    string
		invoices int
		amount   Money
		shareBP  int
	}{
		{"Not yet due", 2, rupees(65000), 3333},
		{"1-30 days", 1, rupees(50000), 2564},
		{"31-60 days", 1, rupees(60000), 3077},
		{"61-90 days", 0, 0, 0},
		{"Over 90 days", 1, rupees(20000), 1026},
	}
	if len(s.Buckets) != len(want) {
		t.Fatalf("%d buckets, want %d", len(s.Buckets), len(want))
	}
	var total Money
	for i, w := range want {
		got := s.Buckets[i]
		if got.Label != w.label || got.Invoices != w.invoices || got.Amount != w.amount || got.ShareBP != w.shareBP {
			t.Errorf("bucket %d = %+v, want %+v", i, got, w)
		}
		total += got.Amount
	}
	if total != s.Outstanding {
		t.Errorf("buckets add to %s, outstanding is %s", total, s.Outstanding)
	}
}

func TestBucketBoundaries(t *testing.T) {
	b := New()
	due := day("2026-03-31")
	if _, err := b.Put(Invoice{Number: "X", Customer: "X", IssuedOn: day("2026-03-01"), DueOn: due, Amount: rupees(1000)}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		after      int // days after the due date
		status     Status
		days       int
		wantBucket string
	}{
		{-1, StatusOpen, 0, "Not yet due"},
		{0, StatusOpen, 0, "Not yet due"}, // payable through the whole of the due date
		{1, StatusOverdue, 1, "1-30 days"},
		{30, StatusOverdue, 30, "1-30 days"},
		{31, StatusOverdue, 31, "31-60 days"},
		{60, StatusOverdue, 60, "31-60 days"},
		{61, StatusOverdue, 61, "61-90 days"},
		{90, StatusOverdue, 90, "61-90 days"},
		{91, StatusOverdue, 91, "Over 90 days"},
		{400, StatusOverdue, 400, "Over 90 days"},
	}
	labels := BucketLabels(b.Settings.BucketEdges)
	for _, tc := range cases {
		p := b.Positions(due.AddDays(tc.after))[0]
		if p.Status != tc.status || p.DaysOverdue != tc.days || labels[p.Bucket].Label != tc.wantBucket {
			t.Errorf("%d days after due: %s, %d days, %q; want %s, %d days, %q",
				tc.after, p.Status, p.DaysOverdue, labels[p.Bucket].Label, tc.status, tc.days, tc.wantBucket)
		}
	}
}

func TestCustomBucketEdges(t *testing.T) {
	labels := BucketLabels([]int{15, 45})
	got := []string{}
	for _, b := range labels {
		got = append(got, b.Label)
	}
	if strings.Join(got, "|") != "Not yet due|1-15 days|16-45 days|Over 45 days" {
		t.Errorf("labels = %v", got)
	}
	if labels[3].FromDays != 46 || labels[3].ToDays != -1 {
		t.Errorf("open-ended bucket = %+v", labels[3])
	}
}

func TestPositionsOnPastAndFutureDays(t *testing.T) {
	b := worked(t)
	status := func(on Date, number string) Position {
		for _, p := range b.Positions(on) {
			if p.Number == number {
				return p
			}
		}
		t.Fatalf("no invoice %s", number)
		return Position{}
	}
	if p := status(asOf, "F1"); p.Status != StatusFuture || p.Balance != 0 {
		t.Errorf("F1 on 30 Jun = %+v, want future with no balance", p)
	}
	// A1 was paid on 20 Apr: still owed in full the day before, settled on the day.
	if p := status(day("2026-04-19"), "A1"); p.Status != StatusOverdue || p.Balance != rupees(100000) || p.DaysOverdue != 10 {
		t.Errorf("A1 on 19 Apr = %+v, want overdue 10 days on 100000", p)
	}
	if p := status(day("2026-04-20"), "A1"); p.Status != StatusPaid || p.Balance != 0 {
		t.Errorf("A1 on 20 Apr = %+v, want paid", p)
	}
	// B1's part payment came on 20 Mar.
	if p := status(day("2026-03-19"), "B1"); p.Balance != rupees(30000) {
		t.Errorf("B1 on 19 Mar balance = %s, want 30000.00", p.Balance)
	}
	if p := status(asOf, "B1"); p.Balance != rupees(20000) || p.Received != rupees(10000) || p.DaysOverdue != 119 {
		t.Errorf("B1 on 30 Jun = %+v", p)
	}
}

func TestUndatedPaymentCountsFromDueDate(t *testing.T) {
	b := New()
	if _, err := b.Put(Invoice{Number: "U", Customer: "U", IssuedOn: day("2026-03-01"), DueOn: day("2026-03-31"),
		Amount: rupees(1000), Payments: []Payment{{Amount: rupees(1000)}}}); err != nil {
		t.Fatal(err)
	}
	if got := b.Snapshot(day("2026-03-30")).Outstanding; got != rupees(1000) {
		t.Errorf("the day before due: outstanding = %s, want 1000.00", got)
	}
	if got := b.Snapshot(day("2026-03-31")).Outstanding; got != 0 {
		t.Errorf("on the due date: outstanding = %s, want 0.00", got)
	}
	notes := strings.Join(b.Report(day("2026-04-30")).Notes, "\n")
	if !strings.Contains(notes, "1 payment(s) in the book have no date") {
		t.Errorf("the report does not own up to the undated payment: %q", notes)
	}
}

func TestDSOWorkedExample(t *testing.T) {
	d := worked(t).DSO(asOf)

	if d.WindowFrom != day("2026-04-02") || d.WindowTo != asOf || d.WindowDays != 90 {
		t.Errorf("window = %s to %s (%d days), want 2026-04-02 to 2026-06-30 (90)", d.WindowFrom, d.WindowTo, d.WindowDays)
	}
	if d.Sales != rupees(255000) || d.SalesInvoices != 5 {
		t.Errorf("sales = %s over %d invoices, want 255000.00 over 5", d.Sales, d.SalesInvoices)
	}
	if d.Receivables != rupees(195000) {
		t.Errorf("receivables = %s", d.Receivables)
	}
	if !d.Computable {
		t.Fatal("DSO not computable")
	}
	// 195000 / 255000 x 90 = 68.82
	if d.Days != 688 {
		t.Errorf("DSO = %s, want 68.8", d.Days)
	}
	// 65000 / 255000 x 90 = 22.94
	if d.BestPossible != 229 {
		t.Errorf("best possible DSO = %s, want 22.9", d.BestPossible)
	}
	if d.Delinquent != 459 {
		t.Errorf("delinquent days = %s, want 45.9", d.Delinquent)
	}

	// Count-back: June's 65000 of sales is covered whole (30 days, 130000
	// left); May's 130000 of sales is exactly the rest (31 days). 61 days.
	c := d.Countback
	if !c.Computable || c.Days != 610 {
		t.Errorf("count-back DSO = %s (computable %v), want 61.0", c.Days, c.Computable)
	}
	if len(c.Steps) != 2 {
		t.Fatalf("count-back took %d steps, want 2: %+v", len(c.Steps), c.Steps)
	}
	june, may := c.Steps[0], c.Steps[1]
	if june.From != day("2026-06-01") || june.To != asOf || june.Days != 30 || june.Sales != rupees(65000) || june.Counted != 300 || june.Remaining != rupees(130000) {
		t.Errorf("June step = %+v", june)
	}
	if may.From != day("2026-05-01") || may.To != day("2026-05-31") || may.Days != 31 || may.Sales != rupees(130000) || may.Counted != 310 || may.Remaining != 0 {
		t.Errorf("May step = %+v", may)
	}
}

func TestCountbackPartialMonthAndMidMonthStart(t *testing.T) {
	b := New()
	// 60000 raised in June, 90000 in May; 75000 still owed on 15 June.
	for _, inv := range []Invoice{
		{Number: "1", Customer: "X", IssuedOn: day("2026-05-10"), Amount: rupees(90000),
			Payments: []Payment{{On: day("2026-06-01"), Amount: rupees(45000)}}},
		{Number: "2", Customer: "X", IssuedOn: day("2026-06-05"), Amount: rupees(30000)},
		{Number: "3", Customer: "X", IssuedOn: day("2026-06-20"), Amount: rupees(30000)}, // after the day asked about
	} {
		if _, err := b.Put(inv); err != nil {
			t.Fatal(err)
		}
	}
	c := b.DSO(day("2026-06-15")).Countback
	// 1-15 June: sales 30000 < 75000, 15 days, 45000 left.
	// May: sales 90000 covers 45000: 45000/90000 x 31 = 15.5 days. Total 30.5.
	if c.Days != 305 || len(c.Steps) != 2 {
		t.Fatalf("count-back = %s in %d steps, want 30.5 in 2: %+v", c.Days, len(c.Steps), c.Steps)
	}
	if c.Steps[0].Days != 15 || c.Steps[0].Sales != rupees(30000) {
		t.Errorf("part-month step = %+v", c.Steps[0])
	}
}

func TestCountbackWalksThroughAMonthWithNoSales(t *testing.T) {
	b := New()
	if _, err := b.Put(Invoice{Number: "1", Customer: "X", IssuedOn: day("2026-03-15"), Amount: rupees(10000)}); err != nil {
		t.Fatal(err)
	}
	c := b.DSO(day("2026-05-31")).Countback
	// May 31 days and April 30 days have no sales; March's 10000 is all owed: 31 more.
	if c.Days != 920 || len(c.Steps) != 3 {
		t.Errorf("count-back = %s in %d steps, want 92.0 in 3", c.Days, len(c.Steps))
	}
}

func TestDSONotComputable(t *testing.T) {
	empty := New().DSO(asOf)
	if empty.Computable || empty.Countback.Computable || empty.Days != 0 {
		t.Errorf("an empty book has a DSO: %+v", empty)
	}

	// Everything owed is older than the window: there are no sales to divide by.
	b := New()
	if _, err := b.Put(Invoice{Number: "OLD", Customer: "X", IssuedOn: day("2025-01-10"), Amount: rupees(5000)}); err != nil {
		t.Fatal(err)
	}
	d := b.DSO(asOf)
	if d.Computable {
		t.Errorf("DSO worked out with no sales in the window: %+v", d)
	}
	if !d.Countback.Computable || d.Countback.Days <= 900 {
		t.Errorf("count-back should still reach the old invoice: %+v", d.Countback)
	}

	// Nothing owed at all: count-back is a true nought.
	if _, err := b.AddPayment("OLD", Payment{On: day("2025-02-01"), Amount: rupees(5000)}); err != nil {
		t.Fatal(err)
	}
	if c := b.DSO(asOf).Countback; !c.Computable || c.Days != 0 || len(c.Steps) != 0 {
		t.Errorf("count-back with nothing owed = %+v", c)
	}
}

func TestCustomersWorkedExample(t *testing.T) {
	rows := worked(t).Customers(asOf)
	if len(rows) != 3 {
		t.Fatalf("%d customers, want 3: %+v", len(rows), rows)
	}

	bala, asha, chitra := rows[0], rows[1], rows[2]
	if bala.Customer != "Bala & Sons" || asha.Customer != "Asha Traders" || chitra.Customer != "Chitra Stores" {
		t.Fatalf("order = %s, %s, %s; want Bala, Asha, Chitra (most overdue first)", bala.Customer, asha.Customer, chitra.Customer)
	}

	if bala.Outstanding != rupees(70000) || bala.Overdue != rupees(70000) || bala.OpenInvoices != 2 || bala.OldestDays != 119 {
		t.Errorf("Bala = %+v", bala)
	}
	// (20000 x 119 + 50000 x 11) / 70000 = 41.86
	if bala.WeightedDaysOverdue != 419 {
		t.Errorf("Bala weighted days overdue = %s, want 41.9", bala.WeightedDaysOverdue)
	}
	if bala.ShareBP != 5385 || bala.CumulativeShareBP != 5385 {
		t.Errorf("Bala share = %d / cumulative %d, want 5385 / 5385", bala.ShareBP, bala.CumulativeShareBP)
	}
	if bala.SettledInvoices != 0 {
		t.Errorf("Bala has %d settled invoices, want 0", bala.SettledInvoices)
	}
	if got := bala.Buckets; got[1] != rupees(50000) || got[4] != rupees(20000) || got[0] != 0 {
		t.Errorf("Bala buckets = %v", got)
	}

	// The two spellings of Asha are one customer, under the first spelling seen.
	if asha.Outstanding != rupees(100000) || asha.Overdue != rupees(60000) || asha.OpenInvoices != 2 || asha.OldestDays != 46 {
		t.Errorf("Asha = %+v", asha)
	}
	if asha.WeightedDaysOverdue != 460 || asha.ShareBP != 4615 || asha.CumulativeShareBP != 10000 {
		t.Errorf("Asha weighted %s share %d cumulative %d", asha.WeightedDaysOverdue, asha.ShareBP, asha.CumulativeShareBP)
	}
	if asha.SettledInvoices != 1 || asha.AvgDaysLate != 110 {
		t.Errorf("Asha paying habit = %d invoices, %s days late; want 1, 11.0", asha.SettledInvoices, asha.AvgDaysLate)
	}
	if asha.Contact != "Asha" {
		t.Errorf("Asha contact = %q", asha.Contact)
	}

	if chitra.Overdue != 0 || chitra.Outstanding != rupees(25000) || chitra.WeightedDaysOverdue != 0 {
		t.Errorf("Chitra = %+v", chitra)
	}
	if chitra.SettledInvoices != 1 || chitra.AvgDaysLate != -30 {
		t.Errorf("Chitra paying habit = %d invoices, %s; want 1, -3.0 (three days early)", chitra.SettledInvoices, chitra.AvgDaysLate)
	}
}

func TestOverdueListOrder(t *testing.T) {
	got := []string{}
	for _, p := range worked(t).Overdue(asOf) {
		got = append(got, p.Number)
	}
	// Worst customer first; within a customer, the oldest due date first.
	if strings.Join(got, ",") != "B1,B2,A2" {
		t.Errorf("collections order = %v, want B1,B2,A2", got)
	}
}

func TestTrendWorkedExample(t *testing.T) {
	report := worked(t).Report(asOf)
	trend := report.Trend
	labels := []string{}
	for _, p := range trend {
		labels = append(labels, p.Label)
	}
	if strings.Join(labels, "|") != "Mar 2026|Apr 2026|May 2026|Jun 2026" {
		t.Fatalf("trend points = %v", labels)
	}

	// 31 Mar: A1 owed in full and not yet due (100000), B1 20000 overdue.
	// Sales 1 Jan - 31 Mar = 130000. DSO = 120000/130000 x 90 = 83.08.
	march := trend[0]
	if march.On != day("2026-03-31") || march.Outstanding != rupees(120000) || march.Overdue != rupees(20000) || !march.DSOComputable || march.DSO != 831 {
		t.Errorf("March = %+v, want outstanding 120000, overdue 20000, DSO 83.1", march)
	}
	// 30 Apr: A1 paid; A2 60000 not yet due; B1 20000 overdue. Sales 31 Jan -
	// 30 Apr = 30000 + 100000 + 60000 = 190000. DSO = 80000/190000 x 90 = 37.89.
	april := trend[1]
	if april.Outstanding != rupees(80000) || april.Overdue != rupees(20000) || april.DSO != 379 {
		t.Errorf("April = %+v, want outstanding 80000, overdue 20000, DSO 37.9", april)
	}
	june := trend[3]
	if june.On != asOf || june.Outstanding != rupees(195000) || june.DSO != 688 || june.OverdueShareBP != 6667 {
		t.Errorf("June = %+v", june)
	}

	c := report.Change
	if !c.Enough || c.Since != day("2026-03-31") || c.Outstanding != rupees(75000) || c.Overdue != rupees(110000) {
		t.Errorf("change = %+v", c)
	}
	if !c.DSOComputable || c.DSO != -143 {
		t.Errorf("DSO change = %s, want -14.3", c.DSO)
	}
}

func TestTrendShape(t *testing.T) {
	b := worked(t)

	// Mid-month: the last point is the day itself, labelled as a day.
	mid := b.Trend(day("2026-06-15"))
	if last := mid[len(mid)-1]; last.On != day("2026-06-15") || last.Label != "15 Jun 2026" {
		t.Errorf("last point = %+v", last)
	}
	if mid[len(mid)-2].On != day("2026-05-31") {
		t.Errorf("point before last = %s, want 2026-05-31", mid[len(mid)-2].On)
	}

	// Month-ends before the first invoice (1 Feb) are left out, not shown as noughts.
	b.Settings.TrendMonths = 12
	long := b.Trend(asOf)
	if long[0].On != day("2026-02-28") || len(long) != 5 {
		t.Errorf("trend starts %s with %d points, want 2026-02-28 and 5", long[0].On, len(long))
	}

	if got := New().Trend(asOf); len(got) != 0 {
		t.Errorf("an empty book has a trend: %+v", got)
	}
	if c := changeOver(mid[:1]); c.Enough {
		t.Error("one point was reported as a change")
	}
}

func TestReportNotes(t *testing.T) {
	// The worked book: dated payments, settled invoices, history before the window.
	if notes := worked(t).Report(asOf).Notes; len(notes) != 0 {
		t.Errorf("unexpected notes on a clean book: %q", notes)
	}

	// An outstanding-only import: nothing settled, and the book begins inside the window.
	b := New()
	for i, issued := range []string{"2026-05-20", "2026-06-01", "2026-06-10"} {
		if _, err := b.Put(Invoice{Number: string(rune('A' + i)), Customer: "X", IssuedOn: day(issued), Amount: rupees(1000)}); err != nil {
			t.Fatal(err)
		}
	}
	notes := strings.Join(b.Report(asOf).Notes, "\n")
	if !strings.Contains(notes, "Every invoice in the book is unpaid") {
		t.Errorf("no warning about an outstanding-only book: %q", notes)
	}
	if !strings.Contains(notes, "first invoice in the book is dated 2026-05-20") {
		t.Errorf("no warning that the book begins inside the DSO window: %q", notes)
	}
	if notes := New().Report(asOf).Notes; len(notes) != 0 {
		t.Errorf("an empty book has notes: %q", notes)
	}
}

func TestPutValidates(t *testing.T) {
	good := Invoice{Number: "1", Customer: "X", IssuedOn: day("2026-04-01"), Amount: rupees(100)}
	cases := []struct {
		name      string
		change    func(*Invoice)
		wantInErr string
	}{
		{"no number", func(i *Invoice) { i.Number = "  " }, "needs a number"},
		{"no customer", func(i *Invoice) { i.Customer = "" }, "needs a customer"},
		{"no date", func(i *Invoice) { i.IssuedOn = 0 }, "needs an invoice date"},
		{"due before raised", func(i *Invoice) { i.DueOn = day("2026-03-31") }, "before it was raised"},
		{"zero amount", func(i *Invoice) { i.Amount = 0 }, "above zero"},
		{"too large", func(i *Invoice) { i.Amount = MaxInvoice + 1 }, "larger than"},
		{"negative payment", func(i *Invoice) { i.Payments = []Payment{{Amount: -1}} }, "negative payment"},
		{"overpaid", func(i *Invoice) { i.Payments = []Payment{{Amount: rupees(60)}, {Amount: rupees(41)}} }, "more received than was invoiced"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := New()
			inv := good
			tc.change(&inv)
			_, err := b.Put(inv)
			if err == nil || !strings.Contains(err.Error(), tc.wantInErr) {
				t.Errorf("error = %v, want one mentioning %q", err, tc.wantInErr)
			}
			if len(b.Invoices) != 0 {
				t.Error("a rejected invoice was stored")
			}
		})
	}
}

func TestPutFillsDueDateAndReplacesByNumber(t *testing.T) {
	b := New()
	b.Settings.DefaultTermsDays = 45
	saved, err := b.Put(Invoice{Number: " inv  7 ", Customer: "  Asha   Traders ", IssuedOn: day("2026-04-01"), Amount: rupees(100)})
	if err != nil {
		t.Fatal(err)
	}
	if saved.DueOn != day("2026-05-16") {
		t.Errorf("due date = %s, want 2026-05-16 (45 days' credit)", saved.DueOn)
	}
	if saved.Number != "inv 7" || saved.Customer != "Asha Traders" {
		t.Errorf("not tidied: %q, %q", saved.Number, saved.Customer)
	}
	if _, err := b.Put(Invoice{Number: "INV 7", Customer: "Asha Traders", IssuedOn: day("2026-04-01"), Amount: rupees(250)}); err != nil {
		t.Fatal(err)
	}
	if len(b.Invoices) != 1 || b.Invoices[0].Amount != rupees(250) {
		t.Errorf("the same number in a different case did not replace: %+v", b.Invoices)
	}
	if !b.Remove("inv 7") || b.Remove("inv 7") || len(b.Invoices) != 0 {
		t.Error("Remove did not remove exactly once")
	}
}

func TestAddPayment(t *testing.T) {
	b := New()
	if _, err := b.Put(Invoice{Number: "1", Customer: "X", IssuedOn: day("2026-04-01"), Amount: rupees(100)}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddPayment("1", Payment{On: day("2026-04-20"), Amount: rupees(60)}); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]Payment{
		"more than is owed": {On: day("2026-04-21"), Amount: rupees(41)},
		"no date":           {Amount: rupees(10)},
		"nothing":           {On: day("2026-04-21")},
	} {
		if _, err := b.AddPayment("1", p); err == nil {
			t.Errorf("a payment with %s was accepted", name)
		}
	}
	if _, err := b.AddPayment("nope", Payment{On: day("2026-04-21"), Amount: 1}); err == nil {
		t.Error("a payment against a missing invoice was accepted")
	}
	inv, _ := b.Find("1")
	if inv.Received() != rupees(60) || len(inv.Payments) != 1 {
		t.Errorf("rejected payments changed the invoice: %+v", inv)
	}
	// An earlier payment added later is kept in date order.
	if _, err := b.AddPayment("1", Payment{On: day("2026-04-10"), Amount: rupees(40)}); err != nil {
		t.Fatal(err)
	}
	inv, _ = b.Find("1")
	if inv.Payments[0].On != day("2026-04-10") || inv.ReceivedBy(day("2026-04-15")) != rupees(40) {
		t.Errorf("payments out of order: %+v", inv.Payments)
	}
}

func TestMergeKeepsPaymentHistory(t *testing.T) {
	today := day("2026-06-30")
	sheet := func(received int64, on Date) Invoice {
		inv := Invoice{Number: "1", Customer: "X", IssuedOn: day("2026-04-01"), DueOn: day("2026-05-01"), Amount: rupees(100)}
		if received > 0 {
			inv.Payments = []Payment{{On: on, Amount: rupees(received)}}
		}
		return inv
	}
	b := New()
	if note, err := b.Merge(sheet(30, day("2026-05-10")), today); err != nil || note != "" {
		t.Fatalf("first import: %q, %v", note, err)
	}

	// Same total again: nothing changes.
	if _, err := b.Merge(sheet(30, 0), today); err != nil {
		t.Fatal(err)
	}
	inv, _ := b.Find("1")
	if len(inv.Payments) != 1 || inv.Payments[0].On != day("2026-05-10") {
		t.Errorf("an unchanged total rewrote the history: %+v", inv.Payments)
	}

	// The total went up with a date: the increase is a second payment.
	if _, err := b.Merge(sheet(70, day("2026-06-05")), today); err != nil {
		t.Fatal(err)
	}
	// It went up again with no date: the increase is dated the day of the import.
	if _, err := b.Merge(sheet(100, 0), today); err != nil {
		t.Fatal(err)
	}
	inv, _ = b.Find("1")
	want := []Payment{
		{On: day("2026-05-10"), Amount: rupees(30)},
		{On: day("2026-06-05"), Amount: rupees(40)},
		{On: today, Amount: rupees(30)},
	}
	if len(inv.Payments) != len(want) {
		t.Fatalf("payments = %+v, want %+v", inv.Payments, want)
	}
	for i := range want {
		if inv.Payments[i] != want[i] {
			t.Errorf("payment %d = %+v, want %+v", i, inv.Payments[i], want[i])
		}
	}
	// So a past date still shows what was owed then.
	if got := b.Snapshot(day("2026-05-31")).Outstanding; got != rupees(70) {
		t.Errorf("outstanding on 31 May = %s, want 70.00", got)
	}

	// The total went down: the sheet is a correction, and the note says so.
	note, err := b.Merge(sheet(50, day("2026-06-20")), today)
	if err != nil || !strings.Contains(note, "went down from 100.00 to 50.00") {
		t.Errorf("correction note = %q, %v", note, err)
	}
	inv, _ = b.Find("1")
	if len(inv.Payments) != 1 || inv.Received() != rupees(50) {
		t.Errorf("after a correction: %+v", inv.Payments)
	}

	// A merge that fails validation leaves the invoice as it was.
	bad := sheet(50, day("2026-06-20"))
	bad.Amount = rupees(20)
	if _, err := b.Merge(bad, today); err == nil {
		t.Error("a merge that left more received than invoiced was accepted")
	}
	if inv, _ := b.Find("1"); inv.Amount != rupees(100) {
		t.Errorf("a rejected merge changed the invoice: %+v", inv)
	}
}

func TestSettingsValidate(t *testing.T) {
	if err := DefaultSettings().Validate(); err != nil {
		t.Fatalf("the defaults are not valid: %v", err)
	}
	cases := map[string]func(*Settings){
		"unknown currency":      func(s *Settings) { s.Currency = "USD" },
		"no edges":              func(s *Settings) { s.BucketEdges = nil },
		"edges not ascending":   func(s *Settings) { s.BucketEdges = []int{30, 30, 90} },
		"edge of nought":        func(s *Settings) { s.BucketEdges = []int{0, 30} },
		"too many edges":        func(s *Settings) { s.BucketEdges = []int{1, 2, 3, 4, 5, 6, 7} },
		"window too short":      func(s *Settings) { s.DSOWindowDays = 1 },
		"window too long":       func(s *Settings) { s.DSOWindowDays = 5000 },
		"negative credit terms": func(s *Settings) { s.DefaultTermsDays = -1 },
		"no trend months":       func(s *Settings) { s.TrendMonths = 0 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			s := DefaultSettings()
			s.BucketEdges = append([]int{}, s.BucketEdges...)
			change(&s)
			if s.Validate() == nil {
				t.Errorf("accepted: %+v", s)
			}
		})
	}
}

func TestNormaliseRepairsABookFromDisk(t *testing.T) {
	b := &Book{Settings: Settings{Currency: "PHP"}, Invoices: []Invoice{
		{Number: "2", Customer: "X", IssuedOn: day("2026-05-01"), Amount: 100},
		{Number: "1", Customer: "X", IssuedOn: day("2026-04-01"), Amount: 100},
	}}
	b.Normalise()
	if b.Settings.Currency != "PHP" || b.Settings.DSOWindowDays != 90 || len(b.Settings.BucketEdges) != 3 {
		t.Errorf("settings = %+v, want the defaults with PHP kept", b.Settings)
	}
	if b.Invoices[0].Number != "1" || b.Invoices[0].Payments == nil {
		t.Errorf("invoices not ordered or payments left nil: %+v", b.Invoices)
	}
}
