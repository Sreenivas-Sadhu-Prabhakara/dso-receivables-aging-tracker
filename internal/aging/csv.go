package aging

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
)

// A column in an import file, whatever the sheet happens to call it.
type column int

const (
	colNumber column = iota
	colCustomer
	colContact
	colIssued
	colDue
	colAmount
	colPaid
	colBalance
	colPaidOn
	columnCount
)

// headerNames maps the headings sheets and ledger exports actually use onto
// the columns. A heading is matched with its case, spaces and punctuation
// removed, so "Invoice No.", "invoice_no" and "INVOICE NO" are one heading.
var headerNames = map[string]column{
	"invoice": colNumber, "invoiceno": colNumber, "invoicenumber": colNumber, "invoicenum": colNumber,
	"invoiceid": colNumber, "invno": colNumber, "bill": colNumber, "billno": colNumber, "billnumber": colNumber,
	"ref": colNumber, "refno": colNumber, "reference": colNumber, "vchno": colNumber, "voucherno": colNumber,
	"vouchernumber": colNumber, "docno": colNumber, "number": colNumber, "sino": colNumber,

	"customer": colCustomer, "customername": colCustomer, "party": colCustomer, "partyname": colCustomer,
	"partysname": colCustomer, "client": colCustomer, "clientname": colCustomer, "buyer": colCustomer,
	"buyername": colCustomer, "name": colCustomer, "account": colCustomer, "accountname": colCustomer,
	"soldto": colCustomer, "debtor": colCustomer,

	"contact": colContact, "contactperson": colContact, "contactno": colContact, "phone": colContact,
	"phoneno": colContact, "mobile": colContact, "mobileno": colContact, "email": colContact, "whatsapp": colContact,

	"date": colIssued, "invoicedate": colIssued, "invdate": colIssued, "billdate": colIssued, "issued": colIssued,
	"issuedon": colIssued, "issuedate": colIssued, "docdate": colIssued, "voucherdate": colIssued,

	"due": colDue, "duedate": colDue, "dueon": colDue, "paymentdue": colDue, "paymentduedate": colDue,

	"amount": colAmount, "invoiceamount": colAmount, "invoicevalue": colAmount, "invoicetotal": colAmount,
	"total": colAmount, "totalamount": colAmount, "billamount": colAmount, "value": colAmount,
	"grossamount": colAmount, "openingamount": colAmount,

	"paid": colPaid, "paidamount": colPaid, "amountpaid": colPaid, "received": colPaid, "receivedamount": colPaid,
	"amountreceived": colPaid, "receipts": colPaid, "collected": colPaid,

	"balance": colBalance, "balancedue": colBalance, "balanceamount": colBalance, "outstanding": colBalance,
	"outstandingamount": colBalance, "pending": colBalance, "pendingamount": colBalance, "amountdue": colBalance,
	"dueamount": colBalance, "closingbalance": colBalance,

	"paidon": colPaidOn, "paiddate": colPaidOn, "datepaid": colPaidOn, "paymentdate": colPaidOn,
	"receivedon": colPaidOn, "receiveddate": colPaidOn, "receiptdate": colPaidOn, "lastpaymentdate": colPaidOn,
}

func headerKey(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mapHeader reads a row as headings. It is a header row when it names the four
// columns nothing can be worked out without.
func mapHeader(row []string) (cols [columnCount]int, ok bool) {
	for i := range cols {
		cols[i] = -1
	}
	for i, cell := range row {
		if col, known := headerNames[headerKey(cell)]; known && cols[col] < 0 {
			cols[col] = i
		}
	}
	return cols, cols[colNumber] >= 0 && cols[colCustomer] >= 0 && cols[colIssued] >= 0 && cols[colAmount] >= 0
}

// ImportedRow is one invoice read from a file, with the line it came from so a
// problem found later can still point at it.
type ImportedRow struct {
	Line    int
	Invoice Invoice
}

// headerSearchRows is how far down the file a header row is looked for. Ledger
// exports put the company name and the report title above the headings.
const headerSearchRows = 20

// ReadInvoicesCSV reads a sheet of invoices: one row per invoice, with a
// heading row naming at least the invoice number, the customer, the invoice
// date and the amount. Due date, amount received (or the balance still due),
// the date it was received and a contact are read when present.
//
// A row that cannot be read becomes a warning naming its line and is left out;
// the rest of the file still comes in. Only a file with no usable heading row
// is refused outright.
func ReadInvoicesCSV(r io.Reader, order DateOrder) (rows []ImportedRow, warnings []string, err error) {
	buffered := bufio.NewReader(r)
	// Excel writes a byte-order mark at the front of a UTF-8 CSV.
	if mark, _ := buffered.Peek(3); string(mark) == "\xef\xbb\xbf" {
		_, _ = buffered.Discard(3) // the three bytes were just peeked, so this cannot fail
	}
	reader := csv.NewReader(buffered)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	// A sheet pasted from a spreadsheet arrives tab-separated; some locales
	// export with semicolons. The first line settles it.
	if first, _ := buffered.Peek(4096); len(first) > 0 {
		line, _, _ := strings.Cut(string(first), "\n")
		switch {
		case strings.Contains(line, "\t"):
			reader.Comma = '\t'
		case !strings.Contains(line, ",") && strings.Contains(line, ";"):
			reader.Comma = ';'
		}
	}

	var cols [columnCount]int
	haveHeader := false
	seen := map[string]int{}
	cell := func(record []string, col column) string {
		if i := cols[col]; i >= 0 && i < len(record) {
			return strings.TrimSpace(record[i])
		}
		return ""
	}

	for read := 0; ; read++ {
		record, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			var parseErr *csv.ParseError
			if errors.As(readErr, &parseErr) {
				warnings = append(warnings, fmt.Sprintf("line %d: could not be read as CSV and was skipped", parseErr.Line))
				continue
			}
			return nil, nil, fmt.Errorf("reading the file: %w", readErr)
		}
		line, _ := reader.FieldPos(0)
		if !haveHeader {
			if cols, haveHeader = mapHeader(record); !haveHeader && read >= headerSearchRows {
				break
			}
			continue
		}
		if blank(record) {
			continue
		}

		warn := func(format string, args ...any) {
			warnings = append(warnings, fmt.Sprintf("line %d: ", line)+fmt.Sprintf(format, args...)+"; skipped")
		}
		inv := Invoice{
			Number:   cell(record, colNumber),
			Customer: cell(record, colCustomer),
			Contact:  cell(record, colContact),
		}
		if inv.Number == "" {
			// Totals and sub-heading rows have no invoice number; say so
			// rather than drop a real invoice silently.
			warn("no invoice number")
			continue
		}
		if inv.IssuedOn, err = ParseDate(cell(record, colIssued), order); err != nil {
			warn("%v", err)
			continue
		}
		if inv.DueOn, err = ParseDate(cell(record, colDue), order); err != nil {
			warn("%v", err)
			continue
		}
		if inv.Amount, err = ParseMoney(cell(record, colAmount)); err != nil {
			warn("%v", err)
			continue
		}
		paid, err := paidFrom(inv.Amount, cell(record, colPaid), cell(record, colBalance))
		if err != nil {
			warn("%v", err)
			continue
		}
		paidOn, err := ParseDate(cell(record, colPaidOn), order)
		if err != nil {
			warn("%v", err)
			continue
		}
		if paid > 0 {
			inv.Payments = []Payment{{On: paidOn, Amount: paid}}
		}

		key := numberKey(inv.Number)
		if previous, dup := seen[key]; dup {
			warnings = append(warnings, fmt.Sprintf("line %d: invoice %s also appears on line %d; the later line was used", line, inv.Number, rows[previous].Line))
			rows[previous] = ImportedRow{Line: line, Invoice: inv}
			continue
		}
		if len(rows) >= MaxInvoices {
			return nil, nil, fmt.Errorf("the file has more than %d invoices, which is the most this tool handles", MaxInvoices)
		}
		seen[key] = len(rows)
		rows = append(rows, ImportedRow{Line: line, Invoice: inv})
	}

	if !haveHeader {
		return nil, nil, errors.New("no heading row was found. The file needs a row of column headings that names at least the invoice number, the customer, the invoice date and the amount — for example: Invoice No, Customer, Invoice Date, Due Date, Amount, Received, Received On")
	}
	return rows, warnings, nil
}

// paidFrom works out what has been received from whichever the sheet carries:
// an amount-received column, or a balance-still-due column.
func paidFrom(amount Money, paidCell, balanceCell string) (Money, error) {
	if !emptyAmount(paidCell) {
		return ParseMoney(paidCell)
	}
	if emptyAmount(balanceCell) {
		return 0, nil
	}
	balance, err := ParseMoney(balanceCell)
	if err != nil {
		return 0, err
	}
	if balance > amount {
		return 0, fmt.Errorf("the balance %s is more than the invoice amount %s", balance, amount)
	}
	return amount - balance, nil
}

// emptyAmount is a cell that means "nothing": blank, a dash, or nil.
func emptyAmount(cell string) bool {
	switch strings.ToLower(cell) {
	case "", "-", "--", "nil", "n/a", "na":
		return true
	}
	return false
}

func blank(record []string) bool {
	for _, cell := range record {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

// safeCell stops a spreadsheet from running a cell as a formula. A customer
// name is whatever somebody typed; one beginning with = + - or @ would be
// evaluated by Excel when the collections list is opened, so it is written
// with a leading apostrophe, which spreadsheets show as plain text.
func safeCell(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return "'" + text
	}
	return text
}

// WriteOverdueCSV writes the collections list: one row per overdue invoice, in
// the order the calls should be made. Amounts are plain decimals with no
// symbol or grouping so a spreadsheet reads them as numbers.
func WriteOverdueCSV(w io.Writer, overdue []Position, buckets []Bucket) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"Customer", "Contact", "Invoice", "Invoice date", "Due date",
		"Days overdue", "Aging bucket", "Invoice amount", "Received", "Balance due",
	}); err != nil {
		return fmt.Errorf("writing the overdue list: %w", err)
	}
	for _, p := range overdue {
		bucket := ""
		if p.Bucket >= 0 && p.Bucket < len(buckets) {
			bucket = buckets[p.Bucket].Label
		}
		if err := out.Write([]string{
			safeCell(p.Customer), safeCell(p.Contact), safeCell(p.Number),
			p.IssuedOn.String(), p.DueOn.String(), strconv.Itoa(p.DaysOverdue), bucket,
			p.Amount.String(), p.Received.String(), p.Balance.String(),
		}); err != nil {
			return fmt.Errorf("writing the overdue list: %w", err)
		}
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return fmt.Errorf("writing the overdue list: %w", err)
	}
	return nil
}
