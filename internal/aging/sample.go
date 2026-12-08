package aging

import (
	"fmt"
	"strings"
)

// sampleCustomers and sampleRows are an invented book for trying the tool: six
// made-up customers with six different paying habits. None of them is a real
// business.
var sampleCustomers = []struct{ name, contact string }{
	{"Deccan Auto Components (sample)", "Accounts desk"},
	{"Lakshmi Textiles (sample)", "Owner"},
	{"Shree Ganesh Hardware (sample)", "Shop counter"},
	{"Malabar Coastal Foods (sample)", "Purchase manager"},
	{"Sunrise Stationers (sample)", "Owner"},
	{"Kaveri Agro Traders (sample)", "Accounts desk"},
}

// One row: which customer, how many days ago it was raised, the credit period,
// the amount, how much has been received and how many days after the invoice
// date it came. Nothing received means paidAfter is ignored.
var sampleRows = []struct {
	customer, daysAgo, terms int
	amount, paid             string
	paidAfter                int
}{
	// The big customer who pays later each time and now owes four invoices.
	{0, 200, 30, "180000.00", "180000.00", 52},
	{0, 165, 30, "210000.00", "210000.00", 61},
	{0, 130, 30, "195000.00", "195000.00", 78},
	{0, 100, 30, "240000.00", "100000.00", 70},
	{0, 72, 30, "225000.00", "", 0},
	{0, 40, 30, "260000.00", "", 0},
	{0, 12, 30, "230000.00", "", 0},
	// Pays on the due date, every time.
	{1, 190, 30, "85000.00", "85000.00", 28},
	{1, 150, 30, "92000.00", "92000.00", 30},
	{1, 110, 30, "78000.00", "78000.00", 27},
	{1, 75, 30, "96000.00", "96000.00", 31},
	{1, 35, 30, "88000.00", "88000.00", 29},
	{1, 8, 30, "91000.00", "", 0},
	// One old invoice nobody has chased.
	{2, 170, 15, "64000.00", "", 0},
	{2, 95, 15, "41000.00", "41000.00", 20},
	{2, 30, 15, "38000.00", "", 0},
	// Pays in parts.
	{3, 140, 45, "120000.00", "120000.00", 60},
	{3, 88, 45, "135000.00", "60000.00", 50},
	{3, 50, 45, "128000.00", "", 0},
	{3, 15, 45, "110000.00", "", 0},
	// Small, on seven days' credit.
	{4, 120, 7, "12500.50", "12500.50", 10},
	{4, 60, 7, "14800.00", "", 0},
	{4, 20, 7, "9600.75", "9600.75", 6},
	// New customer, first invoice already late.
	{5, 65, 30, "72000.00", "", 0},
	{5, 25, 30, "68000.00", "", 0},
}

// SampleCSV is an invented book of invoices dated back from today, in the
// format the import reads. It is offered so the tool can be tried before any
// real figures go in; every customer name in it says "sample".
func SampleCSV(today Date) string {
	var b strings.Builder
	b.WriteString("Invoice No,Customer,Contact,Invoice Date,Due Date,Amount,Received,Received On\n")
	for i, row := range sampleRows {
		issued := today.AddDays(-row.daysAgo)
		customer := sampleCustomers[row.customer]
		paidOn := ""
		if row.paid != "" {
			paidOn = issued.AddDays(row.paidAfter).String()
		}
		fmt.Fprintf(&b, "SMP-%03d,%s,%s,%s,%s,%s,%s,%s\n",
			i+1, customer.name, customer.contact, issued, issued.AddDays(row.terms), row.amount, row.paid, paidOn)
	}
	return b.String()
}
