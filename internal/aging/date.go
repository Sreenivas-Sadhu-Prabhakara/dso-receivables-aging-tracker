// Package aging is the receivables arithmetic: which invoices are open on a
// given day, how old the money is, how many days of sales it represents, who
// owes the most of it, and which way all of that is moving.
//
// It is pure: no clock, no files, no network. Every function that needs "today"
// is handed the day to work from, so the same book gives the same answer in a
// test and at the counter.
package aging

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Date is a calendar day with no time of day and no zone, counted in days from
// 1 January of year 1 (which is day 1). The zero value means "no date".
//
// A plain day count makes the two things this package does all the time —
// "how many days past due" and "is this on or before that" — a subtraction and
// a comparison.
type Date int

// daysToUnixEpoch is the day number of 1970-01-01 minus one day's worth of
// Unix seconds: day(t) = t.Unix()/86400 + daysToUnixEpoch.
const daysToUnixEpoch = 719163

// Years a typed date may fall in. Outside this it is a typing slip — "0026",
// "2206" — and a slip in a date silently moves an invoice between buckets.
const (
	MinYear = 1970
	MaxYear = 2100
)

// NewDate builds a Date. It normalises like time.Date does, so callers that
// take dates from people must go through ParseDate, which refuses 31 February.
func NewDate(year int, month time.Month, day int) Date {
	return Date(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Unix()/86400 + daysToUnixEpoch)
}

// FromTime is the calendar day t falls on in t's own location.
func FromTime(t time.Time) Date {
	y, m, d := t.Date()
	return NewDate(y, m, d)
}

// Time is midnight UTC at the start of the day.
func (d Date) Time() time.Time {
	return time.Unix((int64(d)-daysToUnixEpoch)*86400, 0).UTC()
}

// Zero reports whether there is no date here.
func (d Date) Zero() bool { return d == 0 }

// AddDays moves forward n days, or back if n is negative.
func (d Date) AddDays(n int) Date { return d + Date(n) }

// MonthStart is the first day of d's month.
func (d Date) MonthStart() Date {
	y, m, _ := d.Time().Date()
	return NewDate(y, m, 1)
}

// MonthEnd is the last day of d's month.
func (d Date) MonthEnd() Date {
	y, m, _ := d.Time().Date()
	return NewDate(y, m+1, 1) - 1
}

// String is the ISO form, 2026-04-01, or empty for no date.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.Time().Format("2006-01-02")
}

// MonthLabel is the short month and year, "Apr 2026".
func (d Date) MonthLabel() string {
	if d.Zero() {
		return ""
	}
	return d.Time().Format("Jan 2006")
}

// MarshalJSON writes the ISO form, or an empty string for no date.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON reads the ISO form only. The data file and the interface both
// speak ISO; the looser spellings are for spreadsheets and go through ParseDate.
func (d *Date) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return fmt.Errorf("a date must be text like 2026-04-01: %w", err)
	}
	parsed, err := ParseDate(text, DayFirst)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// DateOrder says how to read a date written with numbers only, like 04/05/2026.
// India writes the day first; the Philippines usually writes the month first.
// Nothing in the text itself can settle it, so the person importing says which.
type DateOrder string

const (
	DayFirst   DateOrder = "dmy"
	MonthFirst DateOrder = "mdy"
)

// ParseDateOrder reads the import option. Empty means day first.
func ParseDateOrder(text string) (DateOrder, error) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "", "dmy":
		return DayFirst, nil
	case "mdy":
		return MonthFirst, nil
	}
	return "", fmt.Errorf("%q is not a date order: use dmy (day first) or mdy (month first)", text)
}

var monthNames = map[string]time.Month{
	"jan": time.January, "feb": time.February, "mar": time.March, "apr": time.April,
	"may": time.May, "jun": time.June, "jul": time.July, "aug": time.August,
	"sep": time.September, "oct": time.October, "nov": time.November, "dec": time.December,
}

// ParseDate reads a date the way spreadsheets and accounting exports write
// them. Empty text is no date and not an error.
//
// Accepted: 2026-04-01 and 2026/04/01 (year first, never ambiguous);
// 1-Apr-2026, 1 April 2026, Apr 1, 2026 and 1-Apr-26 (a named month, never
// ambiguous); and 01/04/2026, 01-04-2026, 01.04.2026, read day first or month
// first as order says. A two-digit year is taken as 20xx. A time of day after
// the date, which some exports add, is ignored.
func ParseDate(text string, order DateOrder) (Date, error) {
	original := strings.TrimSpace(text)
	if original == "" {
		return 0, nil
	}
	body := original
	// "2026-04-01T00:00:00" and "01/04/2026 00:00": drop the time of day.
	if cut := strings.IndexAny(body, "T "); cut > 0 && strings.Contains(body[cut:], ":") {
		body = body[:cut]
	}
	parts := strings.FieldsFunc(body, func(r rune) bool {
		return r == '-' || r == '/' || r == '.' || r == ' ' || r == ','
	})
	if len(parts) != 3 {
		return 0, fmt.Errorf("%q is not a date this tool can read; write it like 2026-04-01 or 01/04/2026", original)
	}

	bad := func(why string) (Date, error) {
		return 0, fmt.Errorf("%q is not a date: %s", original, why)
	}

	var yearText, monthText, dayText string
	switch {
	case len(parts[0]) == 4 && isDigits(parts[0]):
		yearText, monthText, dayText = parts[0], parts[1], parts[2]
	case !isDigits(parts[1]):
		dayText, monthText, yearText = parts[0], parts[1], parts[2]
	case !isDigits(parts[0]):
		monthText, dayText, yearText = parts[0], parts[1], parts[2]
	case order == MonthFirst:
		monthText, dayText, yearText = parts[0], parts[1], parts[2]
	default:
		dayText, monthText, yearText = parts[0], parts[1], parts[2]
	}

	year, err := strconv.Atoi(yearText)
	if err != nil || !isDigits(yearText) || (len(yearText) != 4 && len(yearText) != 2) {
		return bad("the year should be four digits")
	}
	if len(yearText) == 2 {
		year += 2000
	}
	if year < MinYear || year > MaxYear {
		return bad(fmt.Sprintf("the year %d is outside %d to %d", year, MinYear, MaxYear))
	}

	var month time.Month
	if isDigits(monthText) {
		number, _ := strconv.Atoi(monthText)
		if number < 1 || number > 12 {
			if order == MonthFirst {
				return bad(fmt.Sprintf("there is no month %d — if this file writes the day first, import it as day first", number))
			}
			return bad(fmt.Sprintf("there is no month %d — if this file writes the month first, import it as month first", number))
		}
		month = time.Month(number)
	} else {
		lower := strings.ToLower(monthText)
		if len(lower) < 3 {
			return bad("the month is not one this tool knows")
		}
		named, ok := monthNames[lower[:3]]
		if !ok || !strings.HasPrefix(strings.ToLower(named.String()), lower) {
			return bad(fmt.Sprintf("%q is not a month", monthText))
		}
		month = named
	}

	day, err := strconv.Atoi(dayText)
	if err != nil || !isDigits(dayText) || day < 1 {
		return bad("the day should be a number")
	}
	date := NewDate(year, month, day)
	// time.Date rolls 31 February into March; a date that does not survive the
	// round trip was never on the calendar.
	if _, m, d := date.Time().Date(); m != month || d != day {
		return bad(fmt.Sprintf("%s %d has no day %d", month, year, day))
	}
	return date, nil
}

func isDigits(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
