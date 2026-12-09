package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"salescompel/internal/platform"
)

type serveFlags struct {
	addr, publicURL, assets, cert, key string
	accessTTL                          time.Duration
	bulkWorkers                        int
}

// bulkWorkersHelp documents the workers' connection budget.
const bulkWorkersHelp = "Bulk API workers run inside serve; 0 disables them. They use their own records database pool " +
	"(DATABASE_URL) of 2 connections per worker plus 2, separate from the pool requests use"

func parseServeFlags(args []string) (serveFlags, error) {
	var f serveFlags
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.StringVar(&f.addr, "addr", "127.0.0.1:8080", "listen address")
	fs.StringVar(&f.publicURL, "public-url", "", "public OAuth origin")
	fs.DurationVar(&f.accessTTL, "access-token-ttl", 2*time.Hour, "OAuth access token lifetime")
	fs.StringVar(&f.assets, "assets", "web/dist", "built web assets; empty disables UI")
	fs.StringVar(&f.cert, "tls-cert", "", "TLS certificate")
	fs.StringVar(&f.key, "tls-key", "", "TLS private key")
	fs.IntVar(&f.bulkWorkers, "bulk-workers", 2, bulkWorkersHelp)
	if e := fs.Parse(args); e != nil {
		return f, e
	}
	if f.bulkWorkers < 0 {
		return f, errors.New("bulk-workers must not be negative")
	}
	return f, nil
}

// serve runs the HTTP server on s and, unless --bulk-workers=0, a Bulk API
// worker pool on a second records pool opened from the same DATABASE_URL.
func serve(s *platform.Store, args []string, out io.Writer) error {
	f, err := parseServeFlags(args)
	if err != nil {
		return err
	}
	if (f.cert == "") != (f.key == "") {
		return errors.New("both TLS certificate and key required")
	}
	host, _, err := net.SplitHostPort(f.addr)
	if err != nil {
		return errors.New("invalid listen address")
	}
	ip := net.ParseIP(host)
	if f.cert == "" && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("non-loopback listeners require TLS")
	}
	resolvedURL, err := platform.ResolvePublicURL(f.publicURL, f.addr, f.cert != "")
	if err != nil {
		return err
	}
	if f.accessTTL <= 0 {
		return errors.New("access-token-ttl must be positive")
	}
	if err = platform.AssetDir(f.assets); err != nil {
		return err
	}
	done, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err = s.BackfillSearch(done, out); err != nil {
		return err
	}
	server := &http.Server{Addr: f.addr, Handler: platform.NewHandlerWithOptions(s, f.assets, platform.Options{PublicURL: resolvedURL, AccessTokenTTL: f.accessTTL}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	// The worker pool stops with the server: a stop lets each worker's
	// current chunk commit, then the pool returns.
	workers, stopWorkers := context.WithCancel(done)
	defer stopWorkers()
	pool := make(chan error, 1)
	if f.bulkWorkers > 0 {
		// The workers get their own pool, so jobs never starve requests.
		ws, err := platform.OpenBulkWorker(done, os.Getenv("DATABASE_URL"), f.bulkWorkers)
		if err != nil {
			return err
		}
		go func() {
			defer ws.Close() // after every worker has returned
			pool <- ws.RunBulkWorkers(workers, f.bulkWorkers)
		}()
	} else {
		pool <- nil
	}
	errCh := make(chan error, 1)
	go func() {
		if f.cert != "" {
			errCh <- server.ListenAndServeTLS(f.cert, f.key)
		} else {
			errCh <- server.ListenAndServe()
		}
	}()
	log.Printf("SalesCompel candidate listening on %s", f.addr)
	select {
	case err = <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	case <-done.Done():
		shutdownCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		err = server.Shutdown(shutdownCtx)
	}
	stopWorkers()
	return errors.Join(err, <-pool)
}
