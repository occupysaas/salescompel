package load

import (
	"context"
	"io"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// Options are the import load command's settings.
type Options struct {
	Tenant, ActingUser, SourceOrg, UsersFile, Metadata, Namespace string
	// OnConflict is keep (default) or overwrite. BaseRun asserts the base of a delta.
	OnConflict, BaseRun string
	// CheckReport guards the output folder before the first report write.
	CheckReport func() error
	// Out is the report folder; Run writes no reports without one.
	Out    string
	Inputs []string
	// ValidationRules runs validation rules on the loaded rows
	// (--validation-rules=run); loads skip them by default.
	AcceptBlockers, SkipMetadata, ValidationRules bool
	Chunk                                         int
	Progress                                      io.Writer
	// Observe, when set, is told of each committed part of an object.
	Observe func(phase, object string)
	// Version and Commit stamp the dry-run report the load writes.
	Version, Commit string
	Limits          bundle.Limits

	// retryOf is the delta run an --on-conflict overwrite retry continues.
	retryOf string
}

// RecordsBinder runs fn in one records transaction for p. The platform fills
// in the principal's permissions and catalog; p carries the tenant, the
// acting user and load mode.
type RecordsBinder interface {
	Within(ctx context.Context, p policy.Principal, fn func(tx pgx.Tx, ops *records.Tx) error) error
}

// Loader runs one load. in and run are set before the phases run.
type Loader struct {
	db      DB
	records RecordsBinder
	opts    Options

	in    *bundle.Input
	run   *Run
	delta deltaRun
	ids   *IDMap
	actor *actingUser
}

// New returns a loader over the operator pool db.
func New(db DB, rb RecordsBinder, opts Options) *Loader {
	if opts.OnConflict == "" {
		opts.OnConflict = "keep"
	}
	return &Loader{db: db, records: rb, opts: opts}
}

// idMap is the run's ID map, made on first use.
func (l *Loader) idMap() *IDMap {
	if l.ids == nil || l.ids.runID != l.run.ID {
		l.ids = NewIDMap(l.run)
	}
	return l.ids
}

// principal is the load-mode principal acting as the --as user.
func (l *Loader) principal() policy.Principal {
	return policy.Principal{Tenant: l.opts.Tenant, User: l.actor.id, Username: l.actor.username, ProfileID: l.actor.profile, Load: true, LoadValidationRules: l.opts.ValidationRules}
}
