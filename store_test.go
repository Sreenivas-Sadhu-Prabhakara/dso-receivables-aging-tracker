package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/dso-receivables-aging-tracker/internal/aging"
)

func invoice(number string, amount aging.Money) aging.Invoice {
	return aging.Invoice{Number: number, Customer: "Asha Traders", IssuedOn: aging.NewDate(2026, time.April, 1), Amount: amount}
}

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "book-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("opening the store created the data file before anything was saved")
	}

	if err := store.Write(func(b *aging.Book) error {
		b.Settings.Currency = "PHP"
		b.Settings.BucketEdges = []int{15, 45}
		_, err := b.Put(aging.Invoice{Number: "INV-1", Customer: "Dela Cruz Trading", Contact: "Maria",
			IssuedOn: aging.NewDate(2026, time.April, 1), Amount: 1250050,
			Payments: []aging.Payment{{On: aging.NewDate(2026, time.April, 20), Amount: 50050}, {Amount: 100000}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode = %v, want 0600: it names customers and what they owe", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	// Money is stored as whole minor units and dates as ISO text.
	for _, want := range []string{`"amount": 1250050`, `"issuedOn": "2026-04-01"`, `"on": ""`, `"currency": "PHP"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("data file lacks %s:\n%s", want, raw)
		}
	}
	leftovers, _ := filepath.Glob(path + ".tmp-*")
	if len(leftovers) != 0 {
		t.Errorf("temporary files left behind: %v", leftovers)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(b *aging.Book) {
		if len(b.Invoices) != 1 || b.Settings.Currency != "PHP" || len(b.Settings.BucketEdges) != 2 {
			t.Fatalf("reopened book = %+v", b)
		}
		inv := b.Invoices[0]
		if inv.Amount != 1250050 || inv.Received() != 150050 || len(inv.Payments) != 2 || inv.Contact != "Maria" {
			t.Errorf("reopened invoice = %+v", inv)
		}
		if inv.DueOn != aging.NewDate(2026, time.May, 1) {
			t.Errorf("due date = %s, want the default 30 days after 1 April", inv.DueOn)
		}
	})
}

func TestStoreWriteIsAllOrNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(b *aging.Book) error {
		_, err := b.Put(invoice("KEEP", 100))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)

	// fn changes the draft and then fails: neither memory nor the file moves.
	failure := errors.New("half way")
	err = store.Write(func(b *aging.Book) error {
		b.Invoices = nil
		if _, err := b.Put(invoice("LOST", 200)); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("Write returned %v", err)
	}
	store.Read(func(b *aging.Book) {
		if len(b.Invoices) != 1 || b.Invoices[0].Number != "KEEP" {
			t.Errorf("a failed write changed the book in memory: %+v", b.Invoices)
		}
	})
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("a failed write changed the data file")
	}
}

func TestStoreSaveFailureLeavesMemoryAlone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a directory this user cannot write to")
	}
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "book-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // so TempDir can be removed

	err = store.Write(func(b *aging.Book) error {
		_, err := b.Put(invoice("UNSAVED", 100))
		return err
	})
	if !errors.Is(err, errSave) {
		t.Fatalf("Write returned %v, want a save failure", err)
	}
	store.Read(func(b *aging.Book) {
		if len(b.Invoices) != 0 {
			t.Error("the interface would show an invoice that never reached the disk")
		}
	})
}

func TestOpenStoreRefusesAFileItDidNotWrite(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"not json":   "customer,amount\nAsha,100\n",
		"bad date":   `{"invoices":[{"number":"1","customer":"X","issuedOn":"2026-02-30","amount":100}]}`,
		"float cash": `{"invoices":[{"number":"1","customer":"X","issuedOn":"2026-02-03","amount":100.5}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := OpenStore(path); err == nil {
				t.Error("the file was accepted")
			}
			if got, _ := os.ReadFile(path); string(got) != content {
				t.Error("a refused file was modified")
			}
		})
	}

	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(empty); err != nil {
		t.Errorf("an empty file should open as an empty book: %v", err)
	}
}
