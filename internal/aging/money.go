package aging

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Money is an amount in minor units: paise or centavos. Every sum in this
// package is integer arithmetic on these; no amount is ever a float.
type Money int64

// MaxInvoice is the largest single invoice the tool accepts: 100 crore rupees
// or a billion pesos. With MaxInvoices below it keeps every total inside what a
// browser's number type holds exactly, so the interface can show a total
// without rounding it.
const MaxInvoice Money = 1_000_000_000_00

// MaxInvoices is the most invoices one book holds.
const MaxInvoices = 50_000

// String is the plain decimal form, 1234.50, with no symbol and no grouping.
func (m Money) String() string {
	sign := ""
	if m < 0 {
		sign = "-"
		m = -m
	}
	return fmt.Sprintf("%s%d.%02d", sign, int64(m)/100, int64(m)%100)
}

// currencyMarks are stripped from the front of an amount, longest first.
var currencyMarks = []string{"rs.", "inr", "php", "rs", "₹", "₱", "p"}

// ParseMoney reads an amount as a spreadsheet writes it: "1,23,456.78",
// "₹ 1,234.50", "PHP 1,234.5", "1234", "1,234.00 Dr". It reads the digits as
// text and never passes through a float.
//
// It refuses negatives, bracketed negatives, credit balances and more than two
// decimal places, because each of those means the cell is not a plain invoice
// amount and guessing would put a wrong figure in the book.
func ParseMoney(text string) (Money, error) {
	original := strings.TrimSpace(text)
	body := strings.ToLower(strings.ReplaceAll(original, "\u00a0", " "))
	body = strings.TrimSpace(body)
	if body == "" {
		return 0, fmt.Errorf("an amount is missing")
	}
	bad := func(why string) (Money, error) {
		return 0, fmt.Errorf("%q is not an amount: %s", original, why)
	}

	// Tally and similar ledgers mark the side: Dr is money owed to us.
	if strings.HasSuffix(body, "cr") {
		return bad("it is a credit balance; advances and credit notes are not tracked here")
	}
	body = strings.TrimSpace(strings.TrimSuffix(body, "dr"))
	for _, mark := range currencyMarks {
		if strings.HasPrefix(body, mark) {
			body = strings.TrimSpace(strings.TrimPrefix(body, mark))
			break
		}
	}
	if strings.HasPrefix(body, "-") || strings.HasPrefix(body, "(") {
		return bad("negative amounts are not accepted")
	}
	body = strings.ReplaceAll(strings.ReplaceAll(body, ",", ""), " ", "")

	whole, fraction, hasPoint := strings.Cut(body, ".")
	if whole == "" && hasPoint {
		whole = "0"
	}
	if !isDigits(whole) || (hasPoint && fraction != "" && !isDigits(fraction)) {
		return bad("use digits, like 1234.50")
	}
	if len(fraction) > 2 {
		return bad("it has more than two decimal places")
	}
	fraction += strings.Repeat("0", 2-len(fraction))
	if len(whole) > 12 {
		return bad("it is larger than this tool handles")
	}
	major, _ := strconv.ParseInt(whole, 10, 64)
	minor, _ := strconv.ParseInt(fraction, 10, 64)
	return Money(major*100 + minor), nil
}

// mulDivRound is a*b/c rounded half up, for non-negative a and b and positive
// c. The product of a receivables total and a day count can pass what an int64
// holds, so the intermediate goes through big.Int.
func mulDivRound(a, b, c int64) int64 {
	numerator := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	numerator.Mul(numerator, big.NewInt(2))
	numerator.Add(numerator, big.NewInt(c))
	return numerator.Quo(numerator, big.NewInt(2*c)).Int64()
}

// Tenths is a count of days held in tenths of a day, so 47.3 days is 473.
// Days-sales-outstanding is a ratio and deserves one decimal; holding it as an
// integer keeps it exact and comparable.
type Tenths int64

// String is the one-decimal form, 47.3.
func (t Tenths) String() string {
	sign := ""
	if t < 0 {
		sign = "-"
		t = -t
	}
	return fmt.Sprintf("%s%d.%d", sign, int64(t)/10, int64(t)%10)
}
