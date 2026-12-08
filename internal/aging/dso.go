package aging

// DSO is days sales outstanding on one day, worked two ways, with the pieces
// shown so the figure can be checked by hand.
type DSO struct {
	WindowDays  int   `json:"windowDays"`
	WindowFrom  Date  `json:"windowFrom"`
	WindowTo    Date  `json:"windowTo"`
	Receivables Money `json:"receivables"`
	// Sales is everything invoiced inside the window, paid or not.
	Sales         Money `json:"sales"`
	SalesInvoices int   `json:"salesInvoices"`

	// Computable is false when nothing was invoiced in the window: there is no
	// sales figure to divide by, and a DSO would be invented.
	Computable bool `json:"computable"`
	// Days is the simple figure: receivables / sales in the window x days in
	// the window.
	Days Tenths `json:"days"`
	// BestPossible is the same sum using only the receivables not yet due: the
	// DSO this book would show if every customer paid exactly on the due date.
	BestPossible Tenths `json:"bestPossible"`
	// Delinquent is Days less BestPossible: the days added by late payment.
	Delinquent Tenths `json:"delinquent"`

	Countback Countback `json:"countback"`
}

// Countback is DSO by the count-back (exhaustion) method: walk back from the
// day asked about, a month at a time, taking each month's sales off the
// receivables balance until it is used up, and count the days walked. A month
// the balance covers in full counts whole; the last month counts in proportion.
//
// It answers "how many days of our most recent sales are still unpaid", and it
// is not thrown by a busy or a quiet month the way the simple ratio is.
type Countback struct {
	Computable bool            `json:"computable"`
	Days       Tenths          `json:"days"`
	Steps      []CountbackStep `json:"steps"`
}

// CountbackStep is one month of the walk back.
type CountbackStep struct {
	From      Date   `json:"from"`
	To        Date   `json:"to"`
	Days      int    `json:"days"`
	Sales     Money  `json:"sales"`
	Counted   Tenths `json:"counted"`
	Remaining Money  `json:"remaining"` // receivables still unexplained after this month
}

func (b *Book) dso(asOf Date, snapshot Snapshot) DSO {
	window := b.Settings.DSOWindowDays
	out := DSO{
		WindowDays:  window,
		WindowFrom:  asOf.AddDays(1 - window),
		WindowTo:    asOf,
		Receivables: snapshot.Outstanding,
	}

	monthly := map[Date]Money{} // sales by first day of month, up to asOf
	issued := 0
	var earliest Date
	for _, inv := range b.Invoices {
		if inv.IssuedOn > asOf {
			continue
		}
		issued++
		if earliest.Zero() || inv.IssuedOn < earliest {
			earliest = inv.IssuedOn
		}
		monthly[inv.IssuedOn.MonthStart()] += inv.Amount
		if inv.IssuedOn >= out.WindowFrom {
			out.Sales += inv.Amount
			out.SalesInvoices++
		}
	}

	if out.Sales > 0 {
		out.Computable = true
		out.Days = Tenths(mulDivRound(int64(snapshot.Outstanding), int64(window)*10, int64(out.Sales)))
		out.BestPossible = Tenths(mulDivRound(int64(snapshot.NotYetDue), int64(window)*10, int64(out.Sales)))
		out.Delinquent = out.Days - out.BestPossible
	}

	out.Countback.Steps = []CountbackStep{}
	if issued == 0 {
		return out
	}
	out.Countback.Computable = true
	remaining := snapshot.Outstanding
	// The balance is never more than everything invoiced up to asOf, so the
	// walk always ends at or before the month of the first invoice.
	for end := asOf; remaining > 0 && end >= earliest; {
		start := end.MonthStart()
		step := CountbackStep{From: start, To: end, Days: int(end-start) + 1, Sales: monthly[start]}
		if step.Sales >= remaining {
			step.Counted = Tenths(mulDivRound(int64(remaining), int64(step.Days)*10, int64(step.Sales)))
			remaining = 0
		} else {
			step.Counted = Tenths(step.Days * 10)
			remaining -= step.Sales
		}
		step.Remaining = remaining
		out.Countback.Days += step.Counted
		out.Countback.Steps = append(out.Countback.Steps, step)
		end = start - 1
	}
	return out
}

// DSO is days sales outstanding at the end of asOf.
func (b *Book) DSO(asOf Date) DSO {
	return b.dso(asOf, b.Snapshot(asOf))
}
