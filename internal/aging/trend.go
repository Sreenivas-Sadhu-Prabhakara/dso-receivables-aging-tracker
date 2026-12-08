package aging

// TrendPoint is the book on one day of the trend: a month-end, or the day
// asked about.
type TrendPoint struct {
	On             Date   `json:"on"`
	Label          string `json:"label"`
	Outstanding    Money  `json:"outstanding"`
	Overdue        Money  `json:"overdue"`
	OverdueShareBP int    `json:"overdueShareBP"`
	DSOComputable  bool   `json:"dsoComputable"`
	DSO            Tenths `json:"dso"`
}

// Trend is the book at each of the last TrendMonths month-ends and then on
// asOf itself, oldest first. Month-ends before the first invoice are left out:
// there was no book then, and a row of noughts would read as a clean record.
//
// Each point is worked from the same invoices and payments as today's figures,
// asking only "what had been raised and received by then". So the trend is as
// good as the payment dates in the book.
func (b *Book) Trend(asOf Date) []TrendPoint {
	points := []TrendPoint{}
	if len(b.Invoices) == 0 {
		return points
	}
	earliest := b.Invoices[0].IssuedOn
	for _, inv := range b.Invoices {
		earliest = min(earliest, inv.IssuedOn)
	}

	days := []Date{asOf}
	for end := asOf.MonthStart() - 1; len(days) <= b.Settings.TrendMonths; end = end.MonthStart() - 1 {
		days = append(days, end)
	}
	for i := len(days) - 1; i >= 0; i-- {
		day := days[i]
		if day < earliest {
			continue
		}
		snapshot := b.Snapshot(day)
		dso := b.dso(day, snapshot)
		label := day.MonthLabel()
		if day != day.MonthEnd() {
			label = day.Time().Format("2 Jan 2006")
		}
		points = append(points, TrendPoint{
			On: day, Label: label,
			Outstanding: snapshot.Outstanding, Overdue: snapshot.Overdue, OverdueShareBP: snapshot.OverdueShareBP,
			DSOComputable: dso.Computable, DSO: dso.Days,
		})
	}
	return points
}

// TrendChange is the movement from the first point of the trend to the last.
type TrendChange struct {
	Since Date `json:"since"`
	// Outstanding and Overdue are last less first: positive means more money is
	// stuck than at the start.
	Outstanding Money `json:"outstanding"`
	Overdue     Money `json:"overdue"`
	// DSO is the change in days, positive when customers are taking longer. It
	// is only set when DSO could be worked out at both ends.
	DSOComputable bool   `json:"dsoComputable"`
	DSO           Tenths `json:"dso"`
	// Enough is false when the trend has fewer than two points and there is
	// nothing to compare.
	Enough bool `json:"enough"`
}

func changeOver(trend []TrendPoint) TrendChange {
	if len(trend) < 2 {
		return TrendChange{}
	}
	first, last := trend[0], trend[len(trend)-1]
	change := TrendChange{
		Enough:      true,
		Since:       first.On,
		Outstanding: last.Outstanding - first.Outstanding,
		Overdue:     last.Overdue - first.Overdue,
	}
	if first.DSOComputable && last.DSOComputable {
		change.DSOComputable = true
		change.DSO = last.DSO - first.DSO
	}
	return change
}
