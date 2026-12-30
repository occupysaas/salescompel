package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/bundle"
	"salescompel/internal/dryrun"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
)

// DryRunOptions are the inputs of a dry run.
type DryRunOptions struct {
	Tenant          string
	Inputs          []string
	Metadata        string // path or ""
	Base            string // the bundle a delta continues, or ""
	Namespace       string // default: the bundle manifest's source namespace
	Limits          bundle.Limits
	Version, Commit string
	Now             time.Time
}

var errFirstRecord = errors.New("first record found")

// DryRun classifies the inputs against the tenant without writing anything.
// Errors are exit-1 cases only: unknown tenant, database failure, unreadable
// input, --metadata combined with a bundle. Everything else is a report item.
func (s *Store) DryRun(ctx context.Context, o DryRunOptions) (dryrun.Report, error) {
	in, err := bundle.Open(o.Inputs, o.Limits)
	if err != nil {
		return dryrun.Report{}, err
	}
	defer in.Close()
	if in.Kind == bundle.KindBundle && o.Metadata != "" {
		return dryrun.Report{}, errors.New("a bundle carries its own metadata; drop --metadata")
	}
	var base *bundle.Input
	if o.Base != "" {
		if in.Manifest == nil || in.Manifest.Delta == nil {
			return dryrun.Report{}, errors.New("--base names the bundle a delta continues; this input is not a delta bundle")
		}
		if base, err = bundle.Open([]string{o.Base}, o.Limits); err != nil {
			return dryrun.Report{}, err
		}
		defer base.Close()
	}
	data := in.Metadata
	invalid := ""
	if o.Metadata != "" {
		if data, invalid, err = readMetadataFile(o.Metadata); err != nil {
			return dryrun.Report{}, err
		}
	}
	namespace := o.Namespace
	if namespace == "" && in.Manifest != nil {
		namespace = in.Manifest.Source.Namespace
	}
	var rest []byte
	var code []mdapi.Component
	if len(data) > 0 {
		if rest, code, err = dryrun.SplitCode(data); err != nil {
			invalid = err.Error()
		}
	}
	metadataGiven := len(data) > 0 || invalid != ""

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return dryrun.Report{}, err
	}
	defer tx.Rollback(ctx)
	snap, check, err := s.dryRunRead(ctx, tx, o.Tenant, rest, invalid, len(data) > 0)
	if err != nil {
		return dryrun.Report{}, err
	}
	view := dryrun.ClassifyMetadataIn(&snap, check, code, namespace, recordsExist(in))
	target := dryrun.Target{Catalog: snap, Meta: view}
	if err := target.EvaluateRules(ctx, tx, in, o.Now); err != nil {
		return dryrun.Report{}, err
	}
	if err := tx.Rollback(ctx); err != nil {
		return dryrun.Report{}, err
	}
	items := append([]dryrun.Item{}, view.Items...)
	items = append(items, dryrun.ClassifyData(in, dryrun.Target{Catalog: snap, Meta: view}, metadataGiven)...)
	items = append(items, dryrun.ClassifyFiles(in)...)
	items = append(items, dryrun.ProblemItems(in.Problems)...)
	items = append(items, dryrun.ClassifyDelta(in, base)...)
	inputs := in.Sources
	if base != nil {
		inputs = append(slices.Clone(inputs), base.Sources...)
	}
	return dryrun.Build(items, dryrun.Meta{Now: o.Now, Version: o.Version, Commit: o.Commit, Tenant: o.Tenant, Inputs: inputs, MetadataGiven: metadataGiven}), nil
}

// dryRunRead loads the catalog and checks the metadata in the caller’s read-only transaction.
func (s *Store) dryRunRead(ctx context.Context, tx pgx.Tx, tenant string, rest []byte, invalid string, haveData bool) (metadata.Snapshot, metadeploy.CheckResult, error) {
	check := metadeploy.CheckResult{ErrorMessage: invalid}
	var err error
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		return metadata.Snapshot{}, check, err
	}
	var exists bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM public.tenants WHERE id=$1)", tenant).Scan(&exists); err != nil {
		return metadata.Snapshot{}, check, err
	}
	if !exists {
		return metadata.Snapshot{}, check, errors.New("unknown tenant")
	}
	snap, err := metadata.LoadSnapshot(ctx, tx, tenant)
	if err != nil {
		return metadata.Snapshot{}, check, err
	}
	if err = metadeploy.AddUncheckedMessages(ctx, tx, &snap); err != nil {
		return metadata.Snapshot{}, check, err
	}
	if invalid == "" && haveData {
		// User "" : the check needs no user.
		if check, err = (&metadeploy.Engine{Pool: s.pool}).Check(ctx, tx, tenant, "", rest); err != nil {
			return metadata.Snapshot{}, check, err
		}
		check.Catalog = &snap
	}
	return snap, check, nil
}

// readMetadataFile reads the --metadata ZIP, capped at mdapi's compressed
// limit. A file over the cap is reported through bad, not as an error.
func readMetadataFile(path string) (data []byte, bad string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	limit := mdapi.DefaultLimits.Compressed
	data, err = io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Sprintf("metadata ZIP is larger than %d bytes", limit), nil
	}
	return data, "", nil
}

// recordsExist reports whether an object file has at least one record. It
// scans an object once and stops at the first record.
func recordsExist(in *bundle.Input) func(string) bool {
	cache := map[string]bool{}
	return func(object string) bool {
		key := strings.ToLower(object)
		if v, ok := cache[key]; ok {
			return v
		}
		found := false
		for name, f := range in.Objects {
			if strings.EqualFold(name, object) {
				f.Rows(func(int, []string) error { found = true; return errFirstRecord })
				break
			}
		}
		cache[key] = found
		return found
	}
}
