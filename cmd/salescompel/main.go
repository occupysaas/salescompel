package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"salescompel/internal/buildinfo"
	"salescompel/internal/platform"
)

func run() error { return dispatch(os.Args[1:], os.Stdout) }
func dispatch(args []string, out io.Writer) error {
	if len(args) < 1 {
		return errors.New("usage: salescompel serve|migrate|metadata|bulk|user|oauth-app|auth-provider|org|admin|extract|import|cutover|export|recyclebin|schema|sharing|layout|currency|person-accounts|provision|version")
	}
	if args[0] == "version" {
		_, err := fmt.Fprintln(out, buildinfo.String())
		return err
	}
	if args[0] == "import" {
		code, err := importEntry(args, out)
		if err == nil && code != 0 {
			return exitError{code}
		}
		return err
	}
	if args[0] == "extract" {
		code, err := extractEntry(args, out, os.Stderr)
		if err == nil && code != 0 {
			return exitError{code}
		}
		return err
	}
	if args[0] == "cutover" {
		code, err := cutoverEntry(args, out, os.Stderr)
		if err == nil && code != 0 {
			return exitError{code}
		}
		return err
	}
	if args[0] == "export" {
		return exportCommand(args[1:], out, os.Stderr, runExport)
	}
	if args[0] == "admin" {
		return adminEntry(args, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if args[0] == "metadata" {
		return metadataCommand(args)
	}
	if args[0] == "bulk" {
		return bulkCommand(args, out)
	}
	if args[0] == "migrate" {
		migrationCtx, stop := context.WithTimeout(context.Background(), 30*time.Minute)
		defer stop()
		return migrateCommand(migrationCtx, args, out)
	}
	if args[0] == "schema" {
		schemaCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		return schemaCommand(schemaCtx, args, out)
	}
	var s *platform.Store
	var err error
	if args[0] == "serve" {
		s, err = platform.OpenRuntime(ctx, platform.StoreConfig{RecordsURL: os.Getenv("DATABASE_URL"), IdentityURL: os.Getenv("AUTH_DATABASE_URL")})
	} else {
		s, err = platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	}
	if err != nil {
		return err
	}
	defer s.Close()
	switch args[0] {
	case "user", "oauth-app", "org":
		return adminCommand(ctx, s, args, out)
	case "auth-provider":
		return authProviderCommand(ctx, s, args, out)
	case "recyclebin":
		return recycleBinCommand(s, args, out)
	case "layout":
		return layoutCommand(ctx, s, args, out)
	case "sharing":
		return sharingCommand(ctx, s, args, out)
	case "person-accounts":
		personCtx, stop := context.WithTimeout(context.Background(), 30*time.Minute)
		defer stop()
		return personAccountsCommand(personCtx, s, args)
	case "currency":
		// Enabling stamps every currency-bearing row of the tenant in one
		// transaction, so it needs more than the 20-second command deadline.
		currencyCtx, stop := context.WithTimeout(context.Background(), 30*time.Minute)
		defer stop()
		return currencyCommand(currencyCtx, s, args)
	case "provision":
		tenant := os.Getenv("SALESCOMPEL_TENANT")
		if e := s.Provision(ctx, os.Getenv("SALESCOMPEL_TOKEN"), platform.Principal{Tenant: tenant, User: os.Getenv("SALESCOMPEL_USER"), Role: os.Getenv("SALESCOMPEL_ROLE")}); e != nil {
			return e
		}
		if code := os.Getenv("SALESCOMPEL_CURRENCY"); code != "" {
			return s.SetCurrency(ctx, tenant, code)
		}
		return nil
	case "serve":
		return serve(s, args[1:], out)
	default:
		return errors.New("unknown command")
	}
}
func main() {
	if err := run(); err != nil {
		var ee exitError
		if errors.As(err, &ee) {
			os.Exit(ee.code)
		}
		fmt.Fprintln(os.Stderr, "SalesCompel:", err)
		os.Exit(1)
	}
}
