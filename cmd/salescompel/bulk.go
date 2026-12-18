package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"salescompel/internal/platform"
)

const bulkUsage = "usage: salescompel bulk worker [--workers N]"

// bulkCommand runs `salescompel bulk worker`: the Bulk API worker loop serve
// runs, standalone, until interrupted. It connects with serve's records
// database URL (DATABASE_URL) and needs no owner or identity login. Flows in
// its jobs send email only with serve's SALESCOMPEL_SMTP_* variables.
func bulkCommand(args []string, out io.Writer) error {
	if len(args) < 2 || args[1] != "worker" {
		return errors.New(bulkUsage)
	}
	fs := flag.NewFlagSet("bulk worker", flag.ContinueOnError)
	fs.SetOutput(out)
	workers := fs.Int("workers", 2, "workers to run; the records pool is raised to 2 connections per worker plus 2")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New(bulkUsage)
	}
	if *workers < 1 {
		return errors.New("bulk worker: --workers must be at least 1")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	mailer, emailLine, err := emailFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	log.Print(emailLine)
	s, err := platform.OpenBulkWorker(ctx, os.Getenv("DATABASE_URL"), *workers)
	if err != nil {
		return err
	}
	defer s.Close()
	s.SetMailer(mailer)
	return s.RunBulkWorkers(ctx, *workers)
}
