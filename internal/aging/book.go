package aging

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Payment is money received against one invoice.
//
// On may be empty: a spreadsheet often says how much has been received without
// saying when. An undated payment is treated as received on the invoice's due
// date — neither early nor late — and the report says how many there are,
// because every figure for a past date leans on that assumption.
type Payment struct {
	On     Date  `json:"on"`
	Amount Money `json:"amount"`
}

// Invoice is one sale on credit and what has been received against it.
type Invoice struct {
	Number   string    `json:"number"`
	Customer string    `json:"customer"`
	Contact  string    `json:"contact"`
	IssuedOn Date      `json:"issuedOn"`
	DueOn    Date      `json:"dueOn"`
	Amount   Money     `json:"amount"`
	Payments []Payment `json:"payments"`
}

// Received is everything recorded against the invoice, whenever it came.
func (inv Invoice) Received() Money {
	var total Money
	for _, p := range inv.Payments {
		total += p.Amount
	}
	return total
}

// ReceivedBy is what had been received by the end of the given day.
func (inv Invoice) ReceivedBy(day Date) Money {
	var total Money
	for _, p := range inv.Payments {
		if inv.paidOn(p) <= day {
			total += p.Amount
		}
	}
	return total
}

// paidOn is the day a payment counts from: its own date, or the due date when
// it has none.
func (inv Invoice) paidOn(p Payment) Date {
	if p.On.Zero() {
		return inv.DueOn
	}
	return p.On
}

// Settings are the few figures the owner chooses. None of them is set by any
// rule; they are conventions, and each one is editable.
type Settings struct {
	// Currency is INR or PHP. It changes the symbol and the digit grouping and
	// nothing else: one book is one currency.
	Currency string `json:"currency"`
	// BucketEdges are the last day of each overdue bucket, ascending. 30, 60, 90
	// gives 1-30, 31-60, 61-90 and over 90.
	BucketEdges []int `json:"bucketEdges"`
	// DSOWindowDays is the period the simple DSO is worked over.
	DSOWindowDays int `json:"dsoWindowDays"`
	// DefaultTermsDays is the credit period given to an invoice that arrives
	// with no due date.
	DefaultTermsDays int `json:"defaultTermsDays"`
	// TrendMonths is how many month-ends the trend looks back over.
	TrendMonths int `json:"trendMonths"`
}

// DefaultSettings are the usual conventions: 30/60/90 buckets, DSO over the
// last 90 days, 30 days' credit, six months of trend.
func DefaultSettings() Settings {
	return Settings{
		Currency:         "INR",
		BucketEdges:      []int{30, 60, 90},
		DSOWindowDays:    90,
		DefaultTermsDays: 30,
		TrendMonths:      6,
	}
}

// Validate refuses settings the arithmetic cannot use.
func (s Settings) Validate() error {
	if s.Currency != "INR" && s.Currency != "PHP" {
		return fmt.Errorf("currency %q is not INR or PHP", s.Currency)
	}
	if len(s.BucketEdges) < 1 || len(s.BucketEdges) > 6 {
		return errors.New("give between one and six aging bucket edges, like 30, 60, 90")
	}
	previous := 0
	for _, edge := range s.BucketEdges {
		if edge <= previous || edge > 3650 {
			return errors.New("aging bucket edges must be whole days, each larger than the one before, like 30, 60, 90")
		}
		previous = edge
	}
	if s.DSOWindowDays < 7 || s.DSOWindowDays > 730 {
		return errors.New("the DSO window must be between 7 and 730 days")
	}
	if s.DefaultTermsDays < 0 || s.DefaultTermsDays > 365 {
		return errors.New("the default credit period must be between 0 and 365 days")
	}
	if s.TrendMonths < 1 || s.TrendMonths > 36 {
		return errors.New("the trend must look back between 1 and 36 months")
	}
	return nil
}

// Book is everything the tool keeps: the invoices and the settings.
type Book struct {
	Settings Settings  `json:"settings"`
	Invoices []Invoice `json:"invoices"`
}

// New is an empty book with the default settings.
func New() *Book {
	return &Book{Settings: DefaultSettings(), Invoices: []Invoice{}}
}

// Normalise repairs a book read from disk: settings that are missing or no
// longer valid fall back to the defaults, and invoices are put in date order so
// the file reads the same however it was built.
func (b *Book) Normalise() {
	if b.Settings.Validate() != nil {
		defaults := DefaultSettings()
		if b.Settings.Currency == "PHP" {
			defaults.Currency = "PHP"
		}
		b.Settings = defaults
	}
	if b.Invoices == nil {
		b.Invoices = []Invoice{}
	}
	for i := range b.Invoices {
		if b.Invoices[i].Payments == nil {
			b.Invoices[i].Payments = []Payment{}
		}
	}
	sort.SliceStable(b.Invoices, func(i, j int) bool {
		a, c := b.Invoices[i], b.Invoices[j]
		if a.IssuedOn != c.IssuedOn {
			return a.IssuedOn < c.IssuedOn
		}
		return a.Number < c.Number
	})
}

// numberKey is how invoice numbers are matched: ignoring case and stray space.
func numberKey(number string) string {
	return strings.ToLower(strings.Join(strings.Fields(number), " "))
}

// CustomerKey is how customer names are matched, so "ABC Traders" and
// "abc  traders" are one customer and not two half-sized ones.
func CustomerKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// Find returns the invoice with that number.
func (b *Book) Find(number string) (Invoice, bool) {
	if i := b.index(number); i >= 0 {
		return b.Invoices[i], true
	}
	return Invoice{}, false
}

func (b *Book) index(number string) int {
	key := numberKey(number)
	for i := range b.Invoices {
		if numberKey(b.Invoices[i].Number) == key {
			return i
		}
	}
	return -1
}

// clean validates an invoice and returns it tidied: trimmed text, a due date
// filled from the default credit period when none was given, payments in date
// order.
func (b *Book) clean(inv Invoice) (Invoice, error) {
	inv.Number = strings.Join(strings.Fields(inv.Number), " ")
	inv.Customer = strings.Join(strings.Fields(inv.Customer), " ")
	inv.Contact = strings.TrimSpace(inv.Contact)

	if inv.Number == "" {
		return inv, errors.New("an invoice needs a number")
	}
	if len(inv.Number) > 60 {
		return inv, errors.New("the invoice number is longer than 60 characters")
	}
	label := "invoice " + inv.Number
	if inv.Customer == "" {
		return inv, fmt.Errorf("%s needs a customer", label)
	}
	if len(inv.Customer) > 120 || len(inv.Contact) > 120 {
		return inv, fmt.Errorf("%s: the customer and contact must each fit in 120 characters", label)
	}
	if inv.IssuedOn.Zero() {
		return inv, fmt.Errorf("%s needs an invoice date", label)
	}
	if inv.DueOn.Zero() {
		inv.DueOn = inv.IssuedOn.AddDays(b.Settings.DefaultTermsDays)
	}
	if inv.DueOn < inv.IssuedOn {
		return inv, fmt.Errorf("%s is due on %s, before it was raised on %s", label, inv.DueOn, inv.IssuedOn)
	}
	for _, d := range []Date{inv.IssuedOn, inv.DueOn} {
		if y := d.Time().Year(); y < MinYear || y > MaxYear {
			return inv, fmt.Errorf("%s has a date outside %d to %d", label, MinYear, MaxYear)
		}
	}
	if inv.Amount <= 0 {
		return inv, fmt.Errorf("%s needs an amount above zero", label)
	}
	if inv.Amount > MaxInvoice {
		return inv, fmt.Errorf("%s is larger than the %s this tool handles", label, MaxInvoice)
	}

	payments := make([]Payment, 0, len(inv.Payments))
	var received Money
	for _, p := range inv.Payments {
		if p.Amount == 0 {
			continue
		}
		if p.Amount < 0 {
			return inv, fmt.Errorf("%s has a negative payment; refunds and credit notes are not tracked here", label)
		}
		received += p.Amount
		if received > inv.Amount {
			return inv, fmt.Errorf("%s has more received than was invoiced (%s); advances and overpayments are not tracked here", label, inv.Amount)
		}
		payments = append(payments, p)
	}
	sort.SliceStable(payments, func(i, j int) bool { return inv.paidOn(payments[i]) < inv.paidOn(payments[j]) })
	inv.Payments = payments
	return inv, nil
}

// Put adds an invoice, or replaces the one with the same number. A rejected
// invoice changes nothing.
func (b *Book) Put(inv Invoice) (Invoice, error) {
	cleaned, err := b.clean(inv)
	if err != nil {
		return Invoice{}, err
	}
	if i := b.index(cleaned.Number); i >= 0 {
		b.Invoices[i] = cleaned
		return cleaned, nil
	}
	if len(b.Invoices) >= MaxInvoices {
		return Invoice{}, fmt.Errorf("the book already holds %d invoices, which is the most this tool handles", MaxInvoices)
	}
	b.Invoices = append(b.Invoices, cleaned)
	return cleaned, nil
}

// Merge brings in one invoice from an import without throwing away what the
// book already knows about it.
//
// The sheet a bookkeeper re-imports every week carries a running "received"
// total, not a list of payments. So when the total for an invoice already in
// the book has gone up, the increase is recorded as a new payment — dated as
// the sheet says, or today when it does not say — and the earlier payments keep
// their dates. That is what lets the trend show when the money actually came.
// If the total went down, the sheet is taken as a correction and replaces the
// history; the returned note says so.
func (b *Book) Merge(inv Invoice, today Date) (note string, err error) {
	existing, found := b.Find(inv.Number)
	if !found {
		_, err := b.Put(inv)
		return "", err
	}
	before, after := existing.Received(), inv.Received()
	switch {
	case after == before:
		inv.Payments = existing.Payments
	case after > before:
		on := today
		if n := len(inv.Payments); n > 0 && !inv.Payments[n-1].On.Zero() {
			on = inv.Payments[n-1].On
		}
		inv.Payments = append(append([]Payment{}, existing.Payments...), Payment{On: on, Amount: after - before})
	default:
		note = fmt.Sprintf("invoice %s: the amount received went down from %s to %s, so its payment history was replaced with the file's figure", inv.Number, before, after)
	}
	if _, err := b.Put(inv); err != nil {
		return "", err
	}
	return note, nil
}

// AddPayment records money received against an invoice.
func (b *Book) AddPayment(number string, payment Payment) (Invoice, error) {
	i := b.index(number)
	if i < 0 {
		return Invoice{}, fmt.Errorf("there is no invoice %q in the book", strings.TrimSpace(number))
	}
	if payment.Amount <= 0 {
		return Invoice{}, errors.New("a payment needs an amount above zero")
	}
	if payment.On.Zero() {
		return Invoice{}, errors.New("a payment needs the date it was received")
	}
	updated := b.Invoices[i]
	updated.Payments = append(append([]Payment{}, updated.Payments...), payment)
	return b.Put(updated)
}

// Remove deletes an invoice and reports whether it was there.
func (b *Book) Remove(number string) bool {
	i := b.index(number)
	if i < 0 {
		return false
	}
	b.Invoices = append(b.Invoices[:i], b.Invoices[i+1:]...)
	return true
}
