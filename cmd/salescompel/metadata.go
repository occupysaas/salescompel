package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"salescompel/internal/credkeys"
	"salescompel/internal/platform"
	"syscall"
)

func metadataCommand(args []string) error {
	if len(args) != 2 || args[1] != "worker" {
		return errors.New("usage: salescompel metadata worker")
	}
	// A malformed key list stops the worker; the error names the variable,
	// never its value (D104-05).
	keys, err := credkeys.FromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer s.Close()
	s.SetCredentialKeys(keys)
	err = s.RunMetadataWorker(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
