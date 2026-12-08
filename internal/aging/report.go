package aging

import (
	"fmt"
	"sort"
)

// Status is where an invoice stood on the day asked about.
type Status string

const (
	StatusFuture  Status = "future"  // raised after the day asked about
	StatusPaid    Status = "paid"    // nothing left to collect
	StatusOpen    Status = "open"    // money owed, not yet past due
	StatusOverdue Status = "overdue" // money owed and past due
)

// Position is one invoice as it stood at the end of a given day.
type Position struct {
	Number      string `json:"number"`
	Customer    string `json:"customer"`
	Contact     string `json:"contact"`
	IssuedOn    Date   `json:"issuedOn"`
	DueOn       Date   `json:"dueOn"`
	Amount      Money  `json:"amount"`
	Received    Money  `json:"received"`
	Balance     Money  `json:"balance"`
	DaysOverdue int    `json:"daysOverdue"` // 0 unless overdue
	Bucket      int    `json:"bucket"`      // index into the bucket list; 0 is not yet due
	Status      Status `json:"status"`
}

// Bucket is one band of the aging schedule.
type Bucket struct {
	Label    string `json:"label"`
	FromDays int    `json:"fromDays"` // first day past due in the band; 0 for not yet due
	ToDays   int    `json:"toDays"`   // last day in the band; -1 when it has no upper end
	Invoices int    `json:"invoices"`
	Amount   Money  `json:"amount"`
	ShareBP  int    `json:"shareBP"` // share of everything outstanding, in hundredths of a per cent
}

// BucketLabels names the bands the edges make: not yet due, then one band per
// edge, then everything older.
func BucketLabels(edges []int) []Bucket {
	out := []Bucket{{Label: "Not yet due"}}
	from := 1
	for _, edge := range edges {
		out = append(out, Bucket{Label: fmt.Sprintf("%d-%d days", from, edge), FromDays: from, ToDays: edge})
		from = edge + 1
	}
	return append(out, Bucket{Label: fmt.Sprintf("Over %d days", from-1), FromDays: from, ToDays: -1})
}

// bucketFor is the band an invoice that many days past due falls in. An invoice
// is not overdue on its due date: it is payable through the whole of that day.
func bucketFor(daysOverdue int, edges []int) int {
	if daysOverdue <= 0 {
		return 0
	}
	for i, edge := range edges {
		if daysOverdue <= edge {
			return i + 1
		}
	}
	return len(edges) + 1
}

// Positions is every invoice in the book as it stood at the end of asOf, in the
// book's own order.
func (b *Book) Positions(asOf Date) []Position {
	out := make([]Position, 0, len(b.Invoices))
	for _, inv := range b.Invoices {
		p := Position{
			Number: inv.Number, Customer: inv.Customer, Contact: inv.Contact,
			IssuedOn: inv.IssuedOn, DueOn: inv.DueOn, Amount: inv.Amount,
		}
		switch {
		case inv.IssuedOn > asOf:
			p.Status = StatusFuture
		default:
			p.Received = inv.ReceivedBy(asOf)
			p.Balance = inv.Amount - p.Received
			switch {
			case p.Balance <= 0:
				p.Status = StatusPaid
			case asOf > inv.DueOn:
				p.Status = StatusOverdue
				p.DaysOverdue = int(asOf - inv.DueOn)
				p.Bucket = bucketFor(p.DaysOverdue, b.Settings.BucketEdges)
			default:
				p.Status = StatusOpen
			}
		}
		out = append(out, p)
	}
	return out
}

// Snapshot is the aging schedule on one day.
type Snapshot struct {
	AsOf            Date     `json:"asOf"`
	Outstanding     Money    `json:"outstanding"`
	Overdue         Money    `json:"overdue"`
	NotYetDue       Money    `json:"notYetDue"`
	OverdueShareBP  int      `json:"overdueShareBP"`
	OpenInvoices    int      `json:"openInvoices"`
	OverdueInvoices int      `json:"overdueInvoices"`
	OldestDays      int      `json:"oldestDays"`
	Buckets         []Bucket `json:"buckets"`
}

// shareBP is part over whole in hundredths of a per cent, 0 when whole is 0.
func shareBP(part, whole Money) int {
	if whole <= 0 {
		return 0
	}
	return int(mulDivRound(int64(part), 10000, int64(whole)))
}

func snapshotOf(asOf Date, positions []Position, edges []int) Snapshot {
	s := Snapshot{AsOf: asOf, Buckets: BucketLabels(edges)}
	for _, p := range positions {
		if p.Status != StatusOpen && p.Status != StatusOverdue {
			continue
		}
		s.Outstanding += p.Balance
		s.OpenInvoices++
		s.Buckets[p.Bucket].Invoices++
		s.Buckets[p.Bucket].Amount += p.Balance
		if p.Status == StatusOverdue {
			s.Overdue += p.Balance
			s.OverdueInvoices++
			s.OldestDays = max(s.OldestDays, p.DaysOverdue)
		}
	}
	s.NotYetDue = s.Outstanding - s.Overdue
	s.OverdueShareBP = shareBP(s.Overdue, s.Outstanding)
	for i := range s.Buckets {
		s.Buckets[i].ShareBP = shareBP(s.Buckets[i].Amount, s.Outstanding)
	}
	return s
}

// Snapshot is the aging schedule at the end of asOf.
func (b *Book) Snapshot(asOf Date) Snapshot {
	return snapshotOf(asOf, b.Positions(asOf), b.Settings.BucketEdges)
}

// CustomerRow is one customer's share of the problem.
type CustomerRow struct {
	Customer     string  `json:"customer"`
	Contact      string  `json:"contact"`
	OpenInvoices int     `json:"openInvoices"`
	Outstanding  Money   `json:"outstanding"`
	Overdue      Money   `json:"overdue"`
	OldestDays   int     `json:"oldestDays"`
	Buckets      []Money `json:"buckets"` // outstanding by aging band, same order as the schedule
	// WeightedDaysOverdue is the average age of the overdue money itself: each
	// overdue balance weighted by its amount. One old small invoice does not
	// make a customer look worse than a large recent one.
	WeightedDaysOverdue Tenths `json:"weightedDaysOverdue"`
	// ShareBP is this customer's part of all overdue money; CumulativeShareBP
	// adds every customer ranked above, which is what shows how few customers
	// hold most of it.
	ShareBP           int `json:"shareBP"`
	CumulativeShareBP int `json:"cumulativeShareBP"`
	// SettledInvoices and AvgDaysLate describe the habit rather than the
	// balance: over invoices already paid in full whose last payment has a
	// date, how many days after the due date the money came, on average. It is
	// negative for a customer who pays early.
	SettledInvoices int    `json:"settledInvoices"`
	AvgDaysLate     Tenths `json:"avgDaysLate"`
}

// rankCustomers builds the worst-offender table from a day's positions: every
// customer who owes anything, the one with the most overdue money first.
func (b *Book) rankCustomers(asOf Date, positions []Position) []CustomerRow {
	bands := len(b.Settings.BucketEdges) + 2
	type tally struct {
		row          CustomerRow
		weighted     int64 // sum of overdue balance x days overdue, balances in whole currency units
		weight       int64 // sum of those overdue balances, in whole currency units
		lateDays     int64 // sum over settled invoices of (last payment - due date)
		lateInvoices int64
	}
	byKey := map[string]*tally{}
	order := []string{}
	get := func(name string) *tally {
		key := CustomerKey(name)
		t, ok := byKey[key]
		if !ok {
			t = &tally{row: CustomerRow{Customer: name, Buckets: make([]Money, bands)}}
			byKey[key] = t
			order = append(order, key)
		}
		return t
	}

	for _, p := range positions {
		switch p.Status {
		case StatusOpen, StatusOverdue:
			t := get(p.Customer)
			if t.row.Contact == "" {
				t.row.Contact = p.Contact
			}
			t.row.OpenInvoices++
			t.row.Outstanding += p.Balance
			t.row.Buckets[p.Bucket] += p.Balance
			if p.Status == StatusOverdue {
				t.row.Overdue += p.Balance
				t.row.OldestDays = max(t.row.OldestDays, p.DaysOverdue)
				// Whole currency units: the paise do not move an average of
				// days, and it keeps the running product inside an int64.
				t.weighted += int64(p.Balance) / 100 * int64(p.DaysOverdue)
				t.weight += int64(p.Balance) / 100
			}
		}
	}
	// The paying habit, from invoices settled on or before asOf.
	for _, inv := range b.Invoices {
		t, owes := byKey[CustomerKey(inv.Customer)]
		if !owes {
			continue
		}
		if t.row.Contact == "" {
			// The contact may only be written against an older, paid invoice.
			t.row.Contact = inv.Contact
		}
		if inv.IssuedOn > asOf || len(inv.Payments) == 0 || inv.ReceivedBy(asOf) < inv.Amount {
			continue
		}
		last := inv.Payments[len(inv.Payments)-1]
		if last.On.Zero() {
			continue // an undated payment says nothing about how late it was
		}
		t.lateDays += int64(last.On - inv.DueOn)
		t.lateInvoices++
	}

	var totalOverdue Money
	rows := make([]CustomerRow, 0, len(order))
	for _, key := range order {
		t := byKey[key]
		if t.weight > 0 {
			t.row.WeightedDaysOverdue = Tenths(mulDivRound(t.weighted, 10, t.weight))
		} else if t.row.Overdue > 0 {
			t.row.WeightedDaysOverdue = Tenths(t.row.OldestDays * 10)
		}
		if t.lateInvoices > 0 {
			t.row.SettledInvoices = int(t.lateInvoices)
			t.row.AvgDaysLate = Tenths(roundDiv(t.lateDays*10, t.lateInvoices))
		}
		totalOverdue += t.row.Overdue
		rows = append(rows, t.row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, c := rows[i], rows[j]
		if a.Overdue != c.Overdue {
			return a.Overdue > c.Overdue
		}
		if a.OldestDays != c.OldestDays {
			return a.OldestDays > c.OldestDays
		}
		if a.Outstanding != c.Outstanding {
			return a.Outstanding > c.Outstanding
		}
		return CustomerKey(a.Customer) < CustomerKey(c.Customer)
	})
	var running Money
	for i := range rows {
		running += rows[i].Overdue
		rows[i].ShareBP = shareBP(rows[i].Overdue, totalOverdue)
		rows[i].CumulativeShareBP = shareBP(running, totalOverdue)
	}
	return rows
}

// roundDiv is a/b rounded half away from zero, for positive b.
func roundDiv(a, b int64) int64 {
	if a < 0 {
		return -((-a*2 + b) / (2 * b))
	}
	return (a*2 + b) / (2 * b)
}

// Customers is the worst-offender table at the end of asOf.
func (b *Book) Customers(asOf Date) []CustomerRow {
	return b.rankCustomers(asOf, b.Positions(asOf))
}

// overdueList is the collections list: every overdue invoice, grouped by
// customer in worst-offender order, each customer's oldest invoice first.
func overdueList(positions []Position, ranked []CustomerRow) []Position {
	rank := make(map[string]int, len(ranked))
	for i, row := range ranked {
		rank[CustomerKey(row.Customer)] = i
	}
	out := []Position{}
	for _, p := range positions {
		if p.Status == StatusOverdue {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, c := out[i], out[j]
		if ra, rc := rank[CustomerKey(a.Customer)], rank[CustomerKey(c.Customer)]; ra != rc {
			return ra < rc
		}
		if a.DueOn != c.DueOn {
			return a.DueOn < c.DueOn
		}
		return a.Number < c.Number
	})
	return out
}

// Overdue is the collections list at the end of asOf.
func (b *Book) Overdue(asOf Date) []Position {
	positions := b.Positions(asOf)
	return overdueList(positions, b.rankCustomers(asOf, positions))
}

// Report is everything the dashboard shows for one day.
type Report struct {
	AsOf      Date          `json:"asOf"`
	Currency  string        `json:"currency"`
	Invoices  int           `json:"invoices"` // invoices in the book, whatever their state
	Snapshot  Snapshot      `json:"snapshot"`
	DSO       DSO           `json:"dso"`
	Customers []CustomerRow `json:"customers"`
	Overdue   []Position    `json:"overdue"`
	Trend     []TrendPoint  `json:"trend"`
	Change    TrendChange   `json:"change"`
	// Notes are the things that make a figure softer than it looks. They are
	// shown beside the figures, not buried.
	Notes []string `json:"notes"`
}

// Report works out the whole dashboard for the end of asOf.
func (b *Book) Report(asOf Date) Report {
	positions := b.Positions(asOf)
	snapshot := snapshotOf(asOf, positions, b.Settings.BucketEdges)
	customers := b.rankCustomers(asOf, positions)
	trend := b.Trend(asOf)
	return Report{
		AsOf:      asOf,
		Currency:  b.Settings.Currency,
		Invoices:  len(b.Invoices),
		Snapshot:  snapshot,
		DSO:       b.dso(asOf, snapshot),
		Customers: customers,
		Overdue:   overdueList(positions, customers),
		Trend:     trend,
		Change:    changeOver(trend),
		Notes:     b.notes(asOf, positions),
	}
}

// notes lists what the reader should know before trusting the figures.
func (b *Book) notes(asOf Date, positions []Position) []string {
	notes := []string{}
	if len(b.Invoices) == 0 {
		return notes
	}

	undated := 0
	earliest := b.Invoices[0].IssuedOn
	for _, inv := range b.Invoices {
		earliest = min(earliest, inv.IssuedOn)
		for _, p := range inv.Payments {
			if p.On.Zero() {
				undated++
			}
		}
	}
	if undated > 0 {
		notes = append(notes, fmt.Sprintf("%d payment(s) in the book have no date. Each is treated as received on its invoice's due date, so today's balances are right but figures for past dates, and the trend, are approximate.", undated))
	}

	issued, settled := 0, 0
	for _, p := range positions {
		if p.Status == StatusFuture {
			continue
		}
		issued++
		if p.Status == StatusPaid {
			settled++
		}
	}
	if issued >= 3 && settled == 0 {
		notes = append(notes, "Every invoice in the book is unpaid. If you imported an outstanding-only list, the sales figure leaves out everything customers have already paid, and DSO reads higher than it is. Import the paid invoices for the period as well.")
	}

	if windowFrom := asOf.AddDays(1 - b.Settings.DSOWindowDays); earliest > windowFrom && earliest <= asOf {
		notes = append(notes, fmt.Sprintf("The first invoice in the book is dated %s, after the %d-day DSO window opens on %s. If you sold on credit before that and those invoices are not here, sales are understated and DSO reads high.", earliest, b.Settings.DSOWindowDays, windowFrom))
	}
	return notes
}
