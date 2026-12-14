package main

import (
	"context"
	"errors"
	"flag"
	"io"

	"salescompel/internal/platform"
)

// currencyCommand runs `salescompel currency enable --tenant T` (Plan 54).
// Enabling multiple currencies can't be undone.
func currencyCommand(ctx context.Context, s *platform.Store, args []string) error {
	if len(args) < 2 || args[1] != "enable" {
		return errors.New("usage: salescompel currency enable --tenant TENANT")
	}
	fs := flag.NewFlagSet("currency", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenant := fs.String("tenant", "", "tenant")
	if e := fs.Parse(args[2:]); e != nil || fs.NArg() != 0 {
		return errors.New("invalid currency flags")
	}
	return s.EnableMultiCurrency(ctx, *tenant)
}
