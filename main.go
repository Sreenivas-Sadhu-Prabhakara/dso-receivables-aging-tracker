// Command dso-receivables-aging-tracker reads a small business's invoices and
// says where its cash is stuck: how much is owed, how old that money is, how
// many days of sales it represents (DSO), which customers hold most of it, and
// whether it is getting better or worse — and hands the collections call list
// out as a spreadsheet.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: no telemetry, no update check, no accounting-system
// integration.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./dso-receivables-aging-tracker-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("dso-receivables-aging-tracker: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	// While the tool listens only on this machine, it answers only to this
	// machine's own name. Bound anywhere else, the owner has chosen to share it
	// and the check stands down.
	tcp, _ := listener.Addr().(*net.TCPAddr)
	loopbackOnly := tcp != nil && tcp.IP.IsLoopback()

	server := &http.Server{
		Handler:           NewServer(store, ui, time.Now, loopbackOnly),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("DSO and receivables aging tracker")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
