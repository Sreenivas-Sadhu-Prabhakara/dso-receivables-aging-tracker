package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/dso-receivables-aging-tracker/internal/aging"
)

const (
	// maxJSONBytes caps the body of every JSON request; the interface never
	// sends more than one invoice at a time.
	maxJSONBytes = 1 << 20 // 1 MiB
	// maxImportBytes caps an imported sheet. A full book of 50,000 invoices is
	// well inside this.
	maxImportBytes = 16 << 20 // 16 MiB
)

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	// clock is where "today" comes from. It is injected so the tests can ask
	// what the book looks like on a day of their choosing.
	clock func() time.Time
	// loopbackOnly is true when the tool is listening only on this machine, in
	// which case it refuses requests addressed to any other host name.
	loopbackOnly bool
	handler      http.Handler
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS, clock func() time.Time, loopbackOnly bool) *Server {
	s := &Server{store: store, ui: ui, clock: clock, loopbackOnly: loopbackOnly}

	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(ui))

	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/report", s.handleReport)
	mux.HandleFunc("GET /api/invoices", s.handleInvoices)
	mux.HandleFunc("GET /api/overdue.csv", s.handleOverdueCSV)
	mux.HandleFunc("GET /api/sample.csv", s.handleSampleCSV)

	mux.HandleFunc("PUT /api/invoice", s.handlePutInvoice)
	mux.HandleFunc("DELETE /api/invoice", s.handleDeleteInvoice)
	mux.HandleFunc("DELETE /api/invoices", s.handleClearInvoices)
	mux.HandleFunc("POST /api/payment", s.handleAddPayment)
	mux.HandleFunc("DELETE /api/payments", s.handleClearPayments)
	mux.HandleFunc("POST /api/import", s.handleImport)
	mux.HandleFunc("PUT /api/settings", s.handlePutSettings)

	// A page open in another tab must not be able to change the book. Browsers
	// say where a request came from; anything that writes and did not come
	// from this tool's own page is refused.
	s.handler = http.NewCrossOriginProtection().Handler(mux)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page from reading
	// somebody's customer list.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if s.loopbackOnly && !loopbackHost(r.Host) {
		// A request that reached the loopback address under some other name
		// was steered here by a web page (DNS rebinding), not typed by the owner.
		writeError(w, http.StatusForbidden, fmt.Errorf("this tool answers only on localhost, not on %q", r.Host))
		return
	}
	s.handler.ServeHTTP(w, r)
}

// loopbackHost reports whether a Host header names this machine itself.
func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) today() aging.Date { return aging.FromTime(s.clock()) }

// ---------- reads ----------

type stateResponse struct {
	Today    aging.Date     `json:"today"`
	DataFile string         `json:"dataFile"`
	Settings aging.Settings `json:"settings"`
	Defaults aging.Settings `json:"defaults"`
	Invoices int            `json:"invoices"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: s.today(), DataFile: s.store.Path(), Defaults: aging.DefaultSettings()}
	s.store.Read(func(book *aging.Book) {
		out.Settings = book.Settings
		out.Settings.BucketEdges = append([]int{}, book.Settings.BucketEdges...)
		out.Invoices = len(book.Invoices)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out aging.Report
	s.store.Read(func(book *aging.Book) { out = book.Report(asOf) })
	writeJSON(w, http.StatusOK, out)
}

// invoiceView is an invoice as it stood on the day asked about, with the
// payments behind the received figure.
type invoiceView struct {
	aging.Position
	Payments []aging.Payment `json:"payments"`
}

type invoicesResponse struct {
	AsOf     aging.Date     `json:"asOf"`
	Buckets  []aging.Bucket `json:"buckets"`
	Invoices []invoiceView  `json:"invoices"`
}

func (s *Server) handleInvoices(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := invoicesResponse{AsOf: asOf, Invoices: []invoiceView{}}
	s.store.Read(func(book *aging.Book) {
		out.Buckets = aging.BucketLabels(book.Settings.BucketEdges)
		for i, position := range book.Positions(asOf) {
			payments := append([]aging.Payment{}, book.Invoices[i].Payments...)
			out.Invoices = append(out.Invoices, invoiceView{Position: position, Payments: payments})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleOverdueCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var overdue []aging.Position
	var buckets []aging.Bucket
	s.store.Read(func(book *aging.Book) {
		overdue = book.Overdue(asOf)
		buckets = aging.BucketLabels(book.Settings.BucketEdges)
	})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="overdue-list-%s.csv"`, asOf))
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// book and the owner simply downloads it again.
	_ = aging.WriteOverdueCSV(w, overdue, buckets)
}

func (s *Server) handleSampleCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sample-invoices.csv"`)
	// As above: a failed write to the browser has nowhere to be reported.
	_, _ = io.WriteString(w, aging.SampleCSV(s.today()))
}

// ---------- writes ----------

// invoiceRequest is an invoice as the form sends it. The amount travels as the
// text the owner typed, "12500.50", and is read by the same exact parser as an
// imported sheet, so it never passes through a float on either side.
type invoiceRequest struct {
	Number   string     `json:"number"`
	Customer string     `json:"customer"`
	Contact  string     `json:"contact"`
	IssuedOn aging.Date `json:"issuedOn"`
	DueOn    aging.Date `json:"dueOn"`
	Amount   string     `json:"amount"`
}

func (s *Server) handlePutInvoice(w http.ResponseWriter, r *http.Request) {
	var in invoiceRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	amount, err := aging.ParseMoney(in.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved aging.Invoice
	if err := s.store.Write(func(book *aging.Book) error {
		invoice := aging.Invoice{
			Number: in.Number, Customer: in.Customer, Contact: in.Contact,
			IssuedOn: in.IssuedOn, DueOn: in.DueOn, Amount: amount,
		}
		// Editing an invoice's details keeps the payments already recorded.
		if existing, found := book.Find(in.Number); found {
			invoice.Payments = existing.Payments
		}
		var err error
		saved, err = book.Put(invoice)
		return err
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteInvoice(w http.ResponseWriter, r *http.Request) {
	number := r.URL.Query().Get("number")
	if err := s.store.Write(func(book *aging.Book) error {
		if !book.Remove(number) {
			return notFound{fmt.Errorf("there is no invoice %q in the book", number)}
		}
		return nil
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": number})
}

func (s *Server) handleClearInvoices(w http.ResponseWriter, r *http.Request) {
	removed := 0
	if err := s.store.Write(func(book *aging.Book) error {
		removed = len(book.Invoices)
		book.Invoices = []aging.Invoice{}
		return nil
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": removed})
}

type paymentRequest struct {
	Number string     `json:"number"`
	On     aging.Date `json:"on"`
	Amount string     `json:"amount"`
}

func (s *Server) handleAddPayment(w http.ResponseWriter, r *http.Request) {
	var in paymentRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	amount, err := aging.ParseMoney(in.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.On > s.today() {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%s has not happened yet; record a payment on the day it arrives", in.On))
		return
	}
	var saved aging.Invoice
	if err := s.store.Write(func(book *aging.Book) error {
		if _, found := book.Find(in.Number); !found {
			return notFound{fmt.Errorf("there is no invoice %q in the book", in.Number)}
		}
		var err error
		saved, err = book.AddPayment(in.Number, aging.Payment{On: in.On, Amount: amount})
		return err
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleClearPayments removes every payment recorded against one invoice — the
// way to put right a payment typed against the wrong invoice or for the wrong
// amount.
func (s *Server) handleClearPayments(w http.ResponseWriter, r *http.Request) {
	number := r.URL.Query().Get("number")
	var saved aging.Invoice
	if err := s.store.Write(func(book *aging.Book) error {
		existing, found := book.Find(number)
		if !found {
			return notFound{fmt.Errorf("there is no invoice %q in the book", number)}
		}
		existing.Payments = nil
		var err error
		saved, err = book.Put(existing)
		return err
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type importResponse struct {
	Mode     string   `json:"mode"`
	Read     int      `json:"read"`     // invoices the file yielded
	Added    int      `json:"added"`    // new to the book
	Updated  int      `json:"updated"`  // already in the book
	Invoices int      `json:"invoices"` // in the book afterwards
	Warnings []string `json:"warnings"`
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	order, err := aging.ParseDateOrder(query.Get("dateOrder"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(query.Get("mode")))
	if mode == "" {
		mode = "merge"
	}
	if mode != "merge" && mode != "replace" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("mode %q is not \"merge\" or \"replace\"", mode))
		return
	}

	rows, warnings, err := aging.ReadInvoicesCSV(http.MaxBytesReader(w, r.Body, maxImportBytes), order)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, errors.New("that file is too large to import"))
			return
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}

	out := importResponse{Mode: mode, Warnings: warnings}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	today := s.today()
	if err := s.store.Write(func(book *aging.Book) error {
		if mode == "replace" {
			book.Invoices = []aging.Invoice{}
		}
		for _, row := range rows {
			_, existed := book.Find(row.Invoice.Number)
			note, err := book.Merge(row.Invoice, today)
			if err != nil {
				out.Warnings = append(out.Warnings, fmt.Sprintf("line %d: %v; skipped", row.Line, err))
				continue
			}
			if note != "" {
				out.Warnings = append(out.Warnings, fmt.Sprintf("line %d: %s", row.Line, note))
			}
			out.Read++
			if existed {
				out.Updated++
			} else {
				out.Added++
			}
		}
		if out.Read == 0 {
			// Above all in replace mode: a file with nothing usable in it
			// must not empty the book.
			return errors.New("no invoice in that file could be read, so the book was left as it was")
		}
		out.Invoices = len(book.Invoices)
		return nil
	}); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "warnings": out.Warnings})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in aging.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := in.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(book *aging.Book) error {
		book.Settings = in
		return nil
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// notFound marks an error as "that invoice is not in the book", so the handler
// answers 404 rather than 400.
type notFound struct{ error }

// statusFor picks the response code for an error from a write: not found, a
// failure to save (which is this machine's fault, not the request's), or a
// rejected value.
func statusFor(err error) int {
	var missing notFound
	switch {
	case errors.As(err, &missing):
		return http.StatusNotFound
	case errors.Is(err, errSave):
		return http.StatusInternalServerError
	}
	return http.StatusBadRequest
}

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but it can be set to look back — "what did the book look
// like at the end of last quarter?"
func (s *Server) asOfParam(r *http.Request) (aging.Date, error) {
	parsed, err := aging.ParseDate(r.URL.Query().Get("asOf"), aging.DayFirst)
	if err != nil {
		return 0, err
	}
	if parsed.Zero() {
		return s.today(), nil
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxJSONBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	// The status line has gone; a failed write to the browser cannot be reported.
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
