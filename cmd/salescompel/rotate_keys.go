package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/platform"
)

const rotateUsage = "usage: salescompel admin rotate-credential-keys"

// adminEntry runs `salescompel admin rotate-credential-keys`: it re-seals
// every credential secret with the first key of the list and prints the
// counts per key id (D104-28).
func adminEntry(args []string, out io.Writer) error {
	if len(args) != 2 || args[1] != "rotate-credential-keys" {
		return errors.New(rotateUsage)
	}
	// A malformed list stops the command and names the variable, never its
	// value; without a key there is nothing to seal with (D104-05).
	keys, err := credkeys.FromEnv()
	if err != nil {
		return err
	}
	if keys == nil {
		return credkeys.ErrNoKey
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer s.Close()
	rep, err := s.RotateCredentialKeys(ctx, keys)
	if werr := writeRotateReport(out, keys.Primary(), rep); werr != nil && err == nil {
		err = werr
	}
	return err
}

// writeRotateReport prints what the rotation did and the secrets per key id,
// sorted by id. It prints counts and key ids only. A run that stopped before
// the count says so and prints only what its committed batches re-sealed.
func writeRotateReport(out io.Writer, primary string, rep credentials.RotateReport) error {
	if !rep.Counted {
		_, err := fmt.Fprintf(out, "rotation stopped before it finished: %d credential secrets re-sealed with key %s so far; counts per key not taken\n",
			rep.Resealed, primary)
		return err
	}
	if _, err := fmt.Fprintf(out, "re-sealed %d credential secrets with key %s; %d changed while running, %d could not be opened\n",
		rep.Resealed, primary, rep.Changed, rep.Unreadable); err != nil {
		return err
	}
	ids := make([]string, 0, len(rep.Keys))
	for id := range rep.Keys {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if _, err := fmt.Fprintf(out, "key %s: %d secrets\n", id, rep.Keys[id]); err != nil {
			return err
		}
	}
	return nil
}
