package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"salescompel/internal/platform"
)

// purgeBatch is how many bin roots one purge transaction removes.
const purgeBatch = 1000

// recycleBinCommand runs `salescompel recyclebin purge` (Plan 30): in every
// tenant it removes the Recycle Bin roots deleted more than 15 days ago, with
// the rows deleted with them. It prints counts only.
func recycleBinCommand(s *platform.Store, args []string, out io.Writer) error {
	if len(args) != 2 || args[1] != "purge" {
		return errors.New("usage: salescompel recyclebin purge")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
	defer cancel()
	counts, err := s.PurgeRecycleBins(ctx, purgeBatch)
	// The counts of the batches that did commit are printed even on failure.
	if _, e := fmt.Fprintf(out, "tenants processed: %d\nroots purged: %d\nrows purged: %d\ntenants skipped (purge lock held): %d\n",
		counts.Tenants, counts.Roots, counts.Rows, counts.SkippedTenants); e != nil && err == nil {
		err = e
	}
	return err
}
