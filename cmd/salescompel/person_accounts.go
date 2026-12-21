package main

import (
	"context"
	"errors"
	"flag"
	"io"

	"salescompel/internal/platform"
)

func personAccountsCommand(ctx context.Context, s *platform.Store, args []string) error {
	const usage = "usage: salescompel person-accounts enable --tenant TENANT"
	if len(args) < 2 || args[1] != "enable" {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("person-accounts", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenant := fs.String("tenant", "", "tenant")
	if e := fs.Parse(args[2:]); e != nil || fs.NArg() != 0 || *tenant == "" {
		return errors.New(usage)
	}
	return s.EnablePersonAccounts(ctx, *tenant)
}
