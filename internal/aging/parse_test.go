package aging

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	april1 := NewDate(2026, time.April, 1)
	cases := []struct {
		name  string
		text  string
		order DateOrder
		want  Date
	}{
		{"iso", "2026-04-01", DayFirst, april1},
		{"iso with slashes", "2026/04/01", MonthFirst, april1},
		{"iso with time", "2026-04-01T00:00:00", DayFirst, april1},
		{"day first slashes", "01/04/2026", DayFirst, april1},
		{"day first dashes", "1-4-2026", DayFirst, april1},
		{"day first dots", "01.04.2026", DayFirst, april1},
		{"month first", "04/01/2026", MonthFirst, april1},
		{"month first with time", "04/01/2026 00:00", MonthFirst, april1},
		{"named month ledger style", "1-Apr-2026", DayFirst, april1},
		{"named month two digit year", "1-Apr-26", DayFirst, april1},
		{"named month ignores order", "1 April 2026", MonthFirst, april1},
		{"month name first", "Apr 1, 2026", DayFirst, april1},
		{"two digit year numeric", "01/04/26", DayFirst, april1},
		{"leap day", "29/02/2028", DayFirst, NewDate(2028, time.February, 29)},
		{"blank is no date", "   ", DayFirst, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDate(tc.text, tc.order)
			if err != nil {
				t.Fatalf("ParseDate(%q): %v", tc.text, err)
			}
			if got != tc.want {
				t.Errorf("ParseDate(%q) = %s, want %s", tc.text, got, tc.want)
			}
		})
	}
}

func TestParseDateRefuses(t *testing.T) {
	cases := []struct {
		name, text string
		order      DateOrder
		wantInErr  string
	}{
		{"day 13 read as month", "13/04/2026", MonthFirst, "day first"},
		{"month 25 day first", "04/25/2026", DayFirst, "month first"},
		{"31 February", "31/02/2026", DayFirst, "no day 31"},
		{"29 February in a common year", "2026-02-29", DayFirst, "no day 29"},
		{"year typo", "01/04/0026", DayFirst, "year"},
		{"far future typo", "01/04/2206", DayFirst, "outside"},
		{"not a date", "next week", DayFirst, "not a date"},
		{"bad month name", "1-Foo-2026", DayFirst, "not a month"},
		{"month name with junk", "1-Aprx-2026", DayFirst, "not a month"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDate(tc.text, tc.order)
			if err == nil {
				t.Fatalf("ParseDate(%q) = %s, want an error", tc.text, got)
			}
			if !strings.Contains(err.Error(), tc.wantInErr) {
				t.Errorf("error %q does not mention %q", err, tc.wantInErr)
			}
		})
	}
}

func TestDateArithmetic(t *testing.T) {
	d := NewDate(2026, time.March, 3)
	if got := int(NewDate(2026, time.June, 30) - d); got != 119 {
		t.Errorf("3 Mar to 30 Jun = %d days, want 119", got)
	}
	if got := d.AddDays(30).String(); got != "2026-04-02" {
		t.Errorf("AddDays(30) = %s", got)
	}
	if got := d.MonthStart().String(); got != "2026-03-01" {
		t.Errorf("MonthStart = %s", got)
	}
	if got := NewDate(2028, time.February, 10).MonthEnd().String(); got != "2028-02-29" {
		t.Errorf("MonthEnd in a leap February = %s", got)
	}
	if got := NewDate(1, time.January, 1); got != 1 {
		t.Errorf("1 Jan of year 1 is day %d, want 1 so that zero stays free for no date", got)
	}
	// A late-evening local time must stay on its own calendar day.
	manila := time.FixedZone("PHT", 8*3600)
	if got := FromTime(time.Date(2026, time.March, 3, 23, 30, 0, 0, manila)); got != d {
		t.Errorf("FromTime = %s, want %s", got, d)
	}
}

func TestDateJSON(t *testing.T) {
	type wrapper struct {
		On Date `json:"on"`
	}
	raw, err := json.Marshal(wrapper{On: NewDate(2026, time.April, 1)})
	if err != nil || string(raw) != `{"on":"2026-04-01"}` {
		t.Fatalf("marshal = %s, %v", raw, err)
	}
	var back wrapper
	if err := json.Unmarshal([]byte(`{"on":""}`), &back); err != nil || !back.On.Zero() {
		t.Errorf("empty date = %v, %v; want no date", back.On, err)
	}
	if err := json.Unmarshal([]byte(`{"on":"2026-02-30"}`), &back); err == nil {
		t.Error("30 February was accepted from JSON")
	}
	if err := json.Unmarshal([]byte(`{"on":20260401}`), &back); err == nil {
		t.Error("a number was accepted as a date")
	}
}

func TestParseMoney(t *testing.T) {
	cases := []struct {
		text string
		want Money
	}{
		{"1234.50", 123450},
		{"1234", 123400},
		{"1234.5", 123450},
		{"0.05", 5},
		{".5", 50},
		{"1,23,456.78", 12345678},   // Indian grouping
		{"1,234,567.89", 123456789}, // western grouping
		{"₹ 1,234.50", 123450},
		{"₱1,234.50", 123450},
		{"Rs. 500", 50000},
		{"Rs 500", 50000},
		{"INR 500.00", 50000},
		{"PHP 1,000", 100000},
		{"P 1,000.25", 100025},
		{"1,234.00 Dr", 123400},
		{"  75 000.00 ", 7500000},
		// The case a float gets wrong: 0.1 + 0.2 style values must be exact.
		{"1005.10", 100510},
		{"4.35", 435},
	}
	for _, tc := range cases {
		t.Run(tc.text, func(t *testing.T) {
			got, err := ParseMoney(tc.text)
			if err != nil {
				t.Fatalf("ParseMoney(%q): %v", tc.text, err)
			}
			if got != tc.want {
				t.Errorf("ParseMoney(%q) = %d minor units, want %d", tc.text, got, tc.want)
			}
		})
	}
}

func TestParseMoneyRefuses(t *testing.T) {
	for _, text := range []string{
		"", "   ", "-500", "(500.00)", "500.00 Cr", "12.345", "1.234,50",
		"twelve", "12a", "1e5", "9999999999999.00", "₹", "12.3.4",
	} {
		t.Run(text, func(t *testing.T) {
			if got, err := ParseMoney(text); err == nil {
				t.Errorf("ParseMoney(%q) = %d, want an error", text, got)
			}
		})
	}
}

func TestMoneyAndTenthsString(t *testing.T) {
	if got := Money(12345678).String(); got != "123456.78" {
		t.Errorf("Money string = %s", got)
	}
	if got := Money(5).String(); got != "0.05" {
		t.Errorf("Money string = %s", got)
	}
	if got := Money(-250).String(); got != "-2.50" {
		t.Errorf("Money string = %s", got)
	}
	if got := Tenths(688).String(); got != "68.8" {
		t.Errorf("Tenths string = %s", got)
	}
	if got := Tenths(-30).String(); got != "-3.0" {
		t.Errorf("Tenths string = %s", got)
	}
}

func TestMulDivRound(t *testing.T) {
	cases := []struct{ a, b, c, want int64 }{
		{195000_00, 900, 255000_00, 688}, // 68.82 days in tenths
		{1, 1, 2, 1},                     // half rounds up
		{1, 1, 3, 0},
		{2, 1, 3, 1},
		{0, 900, 7, 0},
		// A product far past int64: the largest book times a long window.
		{5_000_000_000_000_000, 7300, 5_000_000_000_000_000, 7300},
	}
	for _, tc := range cases {
		if got := mulDivRound(tc.a, tc.b, tc.c); got != tc.want {
			t.Errorf("mulDivRound(%d, %d, %d) = %d, want %d", tc.a, tc.b, tc.c, got, tc.want)
		}
	}
	for _, tc := range []struct{ a, b, want int64 }{{30, 4, 8}, {-30, 4, -8}, {-10, 4, -3}, {10, 4, 3}, {0, 4, 0}} {
		if got := roundDiv(tc.a, tc.b); got != tc.want {
			t.Errorf("roundDiv(%d, %d) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
