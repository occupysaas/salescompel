package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

var ErrNothingToCompare = errors.New("reconcile: nothing to compare against")
var errInvalid = errors.New("reconcile: invalid input")

type Options struct {
	Tenant, SourceOrg, Metadata, RunID, Namespace, Out string
	Inputs, Bases                                      []string
	Limits                                             bundle.Limits
	Force                                              bool
	Chunk                                              int
	Progress                                           io.Writer
}

type Result struct {
	Exit   int
	Report Report
}

type Reconciler struct {
	db load.DB
	rb load.RecordsBinder
	o  Options
}

func New(db load.DB, rb load.RecordsBinder, o Options) *Reconciler {
	if o.Chunk <= 0 {
		o.Chunk = 200
	}
	// Each quoted 15-character ID and separator uses 18 characters in the
	// SOQL WHERE clause, which is limited to 4,000 characters.
	o.Chunk = min(o.Chunk, 220)
	if o.Out == "" {
		o.Out = "./reconcile-report"
	}
	return &Reconciler{db, rb, o}
}

type comparison struct {
	*Reconciler
	in     *chainInput
	report Report
	actor  policy.Principal
	cat    metadata.Snapshot
	run    *load.Run
	temp   pgx.Tx
	writer *DiffWriter
}

func (r *Reconciler) Run(ctx context.Context) (Result, error) {
	in, err := r.o.open()
	if err != nil {
		return Result{Exit: 3}, err
	}
	defer in.Close()
	if len(in.final.Problems) > 0 {
		return Result{Exit: 3}, fmt.Errorf("%w: %s", errInvalid, in.final.Problems[0].Code)
	}
	for _, layer := range in.layers {
		for _, files := range []map[string]*bundle.ObjectFile{layer.Objects, layer.Deleted} {
			for _, file := range files {
				problems, err := file.Rows(func(_ int, _ []string) error { return ctx.Err() })
				if err != nil {
					return Result{Exit: 1}, err
				}
				if len(problems) > 0 {
					return Result{Exit: 3}, fmt.Errorf("%w: %s", errInvalid, problems[0].Code)
				}
			}
		}
	}
	hash, err := load.InputHash(in.final, r.o.Metadata)
	if err != nil {
		return Result{Exit: 1}, err
	}
	org, _ := load.SourceOrg(r.o.SourceOrg, in.final)
	s := comparison{Reconciler: r, in: in, report: Report{Format: "salescompel-reconcile-report", Version: 1, Tenant: r.o.Tenant, InputHash: hash, SourceOrg: org, StartedAt: time.Now().UTC()}}
	s.temp, err = r.db.Begin(ctx)
	if err != nil {
		return Result{Exit: 1}, err
	}
	defer s.temp.Rollback(context.WithoutCancel(ctx))
	if _, err = s.temp.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", r.o.Tenant); err == nil {
		err = s.selectMode(ctx)
	}
	if err == nil {
		err = s.compare(ctx)
	}
	exit := s.report.ExitCode()
	switch {
	case errors.Is(err, ErrNothingToCompare):
		exit = 5
	case errors.Is(err, errInvalid):
		exit = 3
	case err != nil:
		exit = 1
	}
	return Result{exit, s.report}, err
}

func (s *comparison) selectMode(ctx context.Context) error {
	r := &s.report
	var err error
	if s.o.RunID != "" {
		v := load.Run{ID: s.o.RunID, Tenant: r.Tenant}
		err = s.temp.QueryRow(ctx, "SELECT input_hash,source_org,acting_user,finished_at FROM sc_load.runs WHERE tenant_id=$1 AND id=$2 AND state='complete'", r.Tenant, v.ID).Scan(&v.InputHash, &v.SourceOrg, &v.ActingUser, &r.ReferenceTime)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNothingToCompare
		}
		if err != nil {
			return err
		}
		s.run = &v
		if v.InputHash != r.InputHash {
			r.Notes = append(r.Notes, CodeInputHashDiffers)
		}
	} else {
		s.run, r.ReferenceTime, err = load.CompleteRun(ctx, s.db, r.Tenant, r.InputHash)
		if errors.Is(err, load.ErrRunUnfinished) {
			return ErrNothingToCompare
		}
		if err != nil && !errors.Is(err, load.ErrNoRun) {
			return err
		}
	}
	username := ""
	if s.run != nil {
		r.Mode, r.Run, r.SourceOrg = "load", s.run.ID, s.run.SourceOrg
		username = s.run.ActingUser
		err = s.selectRuns(ctx)
		if err != nil {
			return err
		}
	} else if s.in.delta() {
		return ErrNothingToCompare
	} else {
		var matches bool
		err = s.temp.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_setup.organization WHERE tenant_id=$1 AND id=$2)", r.Tenant, r.SourceOrg).Scan(&matches)
		if err != nil {
			return err
		}
		if !matches {
			return ErrNothingToCompare
		}
		if s.in.final.Manifest == nil {
			return fmt.Errorf("%w: export requires manifest createdAt", errInvalid)
		}
		r.ReferenceTime, err = time.Parse(time.RFC3339Nano, s.in.final.Manifest.CreatedAt)
		if err != nil {
			return fmt.Errorf("%w: manifest createdAt", errInvalid)
		}
		r.Mode = "export"
	}
	id, name, err := load.DefaultActor(ctx, s.db, r.Tenant, username)
	if err != nil {
		return err
	}
	s.actor = policy.Principal{Tenant: r.Tenant, User: id, Username: name}
	return s.rb.Within(ctx, s.actor, func(tx pgx.Tx, _ *records.Tx) error {
		var err error
		s.cat, err = metadata.Load(ctx, tx, r.Tenant)
		return err
	})
}

func (s *comparison) compare(ctx context.Context) error {
	entries, err := os.ReadDir(s.o.Out)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !s.o.Force && len(entries) > 0 {
		return fmt.Errorf("report directory %q is not empty", s.o.Out)
	}
	// Stage differences so a failed scan cannot truncate an existing report.
	if err = os.MkdirAll(s.o.Out, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(s.o.Out, ".reconcile-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	s.writer, err = NewDiffWriter(dir)
	if err != nil {
		return err
	}
	defer s.writer.Close()
	_, err = s.temp.Exec(ctx, `CREATE TEMP TABLE reconcile_seen(id text PRIMARY KEY) ON COMMIT DROP;
CREATE TEMP TABLE reconcile_changed(object text,id text,position bigint,PRIMARY KEY(object,id)) ON COMMIT DROP;
CREATE TEMP TABLE reconcile_missing(object text,parent text,PRIMARY KEY(object,parent)) ON COMMIT DROP;
CREATE TEMP TABLE reconcile_outcomes(row_no bigint,source_id text,code text,fields text[],current_run boolean) ON COMMIT DROP;
CREATE INDEX ON reconcile_outcomes(row_no);
CREATE TEMP TABLE reconcile_hashes(hash text) ON COMMIT DROP`)
	if err != nil {
		return err
	}
	objects := s.in.objects()
	names := slices.Sorted(maps.Keys(objects))
	// Derived parents follow their children, including Opportunity before Campaign.
	slices.SortStableFunc(names, func(a, b string) int { return parentOrder(a) - parentOrder(b) })
	for _, name := range names {
		if err = s.object(ctx, name, objects[name]); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		delete(objects, name) // Release the index of changed IDs before the next object.
	}
	if err = s.deletionGaps(ctx); err != nil {
		return err
	}
	if s.run == nil {
		if err = s.missingObjects(ctx); err != nil {
			return err
		}
	}
	if err = s.writer.Close(); err != nil {
		return err
	}
	s.report.FinishedAt = time.Now().UTC()
	if err = WriteReport(dir, s.report, true); err != nil {
		return err
	}
	dest := filepath.Join(s.o.Out, "differences")
	if s.o.Force {
		if err = os.RemoveAll(dest); err != nil {
			return err
		}
	}
	for _, name := range []string{"differences", "reconcile-report.md", "reconcile-report.json"} {
		if err = os.Rename(filepath.Join(dir, name), filepath.Join(s.o.Out, name)); err != nil {
			return err
		}
	}
	return nil
}

func parentOrder(name string) int {
	switch strings.ToLower(name) {
	case "opportunity", "quote":
		return 1
	case "campaign":
		return 2
	}
	return 0
}

func (s *comparison) add(ctx context.Context, obj string, d Difference, outcome bool) error {
	s.report.count(obj, d, outcome || Explained(d.Code))
	if changedCode(d.Code) {
		// Duplicate input rows and multiple differing fields can identify the
		// same record. Keep the index in scratch storage so memory stays bounded.
		var position int64
		err := s.temp.QueryRow(ctx, `INSERT INTO reconcile_changed AS c VALUES($1,$2,$3)
ON CONFLICT(object,id) DO UPDATE SET position=c.position RETURNING position`, obj, d.TargetID, s.report.ChangedTotal+1).Scan(&position)
		if err != nil {
			return err
		}
		s.report.changedAt(position, d)
	}
	if outcome {
		return s.writer.WriteLoadOutcome(obj, d)
	}
	return s.writer.Write(obj, d)
}
