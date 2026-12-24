package load

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
)

// Report is load-report.json (spec "Reports"): the run, its phases, and
// counts per object and pass. It holds row numbers, IDs, codes, field names
// and counts, never a record value.
type Report struct {
	Format           string         `json:"format"`
	Version          int            `json:"version"`
	Run              string         `json:"run"`
	State            string         `json:"state"`
	InputHash        string         `json:"inputHash"`
	SourceOrg        string         `json:"sourceOrg"`
	Tenant           string         `json:"tenant"`
	ActingUser       string         `json:"actingUser"`
	StartedAt        string         `json:"startedAt"`
	FinishedAt       string         `json:"finishedAt"`
	AcceptedBlockers map[string]int `json:"acceptedBlockers"`
	DryRun           DryRunInfo     `json:"dryRun"`
	MetadataLeftOut  []LeftOut      `json:"metadataLeftOut,omitempty"`
	Phases           []PhaseState   `json:"phases"`
	Objects          []ObjectCounts `json:"objects"`
	Users            UserReport     `json:"users"`
	Files            FileReport     `json:"files"`
	Derived          DerivedReport  `json:"derived"`
	Delta            *DeltaSummary  `json:"delta,omitempty"`
}

// DeltaSummary counts each data or deletion row once. Overwrites also
// count as writes. Missing rows and deletion gaps have no input row.
type DeltaSummary struct {
	Since                string               `json:"since"`
	CoveredUntil         string               `json:"coveredUntil"`
	BaseRun              string               `json:"baseRun"`
	RetryOf              string               `json:"retryOf,omitempty"`
	Updated              int                  `json:"updated"`
	Inserted             int                  `json:"inserted"`
	Restored             int                  `json:"restored"`
	Unchanged            int                  `json:"unchanged"`
	Deleted              int                  `json:"deleted"`
	DeleteNotLoaded      int                  `json:"deleteNotLoaded"`
	DeleteAlreadyDeleted int                  `json:"deleteAlreadyDeleted"`
	ConflictsKept        int                  `json:"conflictsKept"`
	ConflictsOverwritten int                  `json:"conflictsOverwritten"`
	MaybeDeleted         int                  `json:"maybeDeleted"`
	DeletionGaps         []bundle.DeletionGap `json:"deletionGaps"`
	Conflicts            []DeltaConflict      `json:"conflicts,omitempty"`
}

// DeltaConflict identifies the local version seen by the loader.
type DeltaConflict struct {
	Object   string   `json:"object"`
	SourceID string   `json:"sourceId"`
	TargetID string   `json:"targetId"`
	EditedAt string   `json:"editedAt"`
	Fields   []string `json:"fields"`
	Code     string   `json:"code"`
	File     string   `json:"file,omitempty"`
}

// DryRunInfo is the dry run the load started from: its verdict and its
// report's path under the report folder.
type DryRunInfo struct {
	Verdict string `json:"verdict"`
	Report  string `json:"report"`
}

// PhaseState is one phase: complete, running (the first incomplete phase of
// an unfinished run), pending, or abandoned.
type PhaseState struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// ObjectCounts is one object in one phase and pass. Loaded, Already, Skipped,
// Failed, Updated, Unchanged, Deleted, Restored and PendingCascades add up
// to InputRows. In pass 2 (references) loaded
// means the row's deferred lookups were set or it had none, already loaded
// means an earlier run loaded the row, and not-loaded skips rows pass 1
// didn't load (pass 1 reports why).
type ObjectCounts struct {
	Object           string             `json:"object"`
	Phase            string             `json:"phase"`
	Pass             int                `json:"pass"`
	InputRows        int64              `json:"inputRows"`
	Loaded           int64              `json:"loaded"`
	Updated          int64              `json:"updated,omitempty"`
	Unchanged        int64              `json:"unchanged,omitempty"`
	Restored         int64              `json:"restored,omitempty"`
	Deleted          int64              `json:"deleted,omitempty"`
	PendingCascades  int64              `json:"pendingCascades,omitempty"`
	Already          int64              `json:"alreadyLoaded"`
	Skipped          map[string]int64   `json:"skipped"`
	Failed           map[string]int64   `json:"failed"`
	Remapped         map[string]int64   `json:"remapped"`
	Unresolved       map[string]int64   `json:"unresolved"`
	Deferred         map[string]int64   `json:"deferred"`
	Warnings         map[string]int64   `json:"warnings"`
	FirstRows        map[string][]int64 `json:"firstRows"`
	IgnoredColumns   []string           `json:"ignoredColumns"`
	PrefixNotAdopted string             `json:"prefixNotAdopted,omitempty"`

	DeletionGaps []bundle.DeletionGap `json:"deletionGaps,omitempty"`
}

// UserReport is the users phase. CreatedUsers lists every created and
// placeholder user, for the administrator to review and activate.
type UserReport struct {
	Created      int            `json:"created"`
	Placeholders int            `json:"placeholders"`
	Matched      int            `json:"matched"`
	Already      int            `json:"alreadyLoaded"`
	Skipped      int            `json:"skipped"`
	Codes        map[string]int `json:"codes"`
	CreatedUsers []CreatedUser  `json:"createdUsers"`
}

// CreatedUser is a user the load created: its ID and its source ID.
type CreatedUser struct {
	ID       string `json:"id"`
	SourceID string `json:"sourceId"`
}

// FileReport is the files this run stored: records with a body, the bytes
// of their distinct blobs, and bodies that reused a blob.
type FileReport struct {
	Stored  int64 `json:"stored"`
	Bytes   int64 `json:"bytes"`
	Deduped int64 `json:"deduped"`
}

// DerivedReport is the derived phase: parents whose derived values waited
// for it, and how many it recomputed.
type DerivedReport struct {
	Deferred   int64 `json:"deferred"`
	Recomputed int64 `json:"recomputed"`
}

// codeNotLoaded skips a pass-2 row that pass 1 didn't load.
const codeNotLoaded = "not-loaded"

// blockerSkips are skip reasons that lose a row's data, so a load with one
// exits 4. source-deleted rows were deleted in the source, and not-loaded
// rows are already counted in pass 1.
var blockerSkips = map[string]bool{codeIDColumnMissing: true, codeUnresolved: true, codeConflictKept: true, codeSetGroup: true}

func newReport() Report {
	return Report{Format: "salescompel-load-report", Version: 1, AcceptedBlockers: map[string]int{},
		Phases: []PhaseState{}, Objects: []ObjectCounts{},
		Users: UserReport{Codes: map[string]int{}, CreatedUsers: []CreatedUser{}}}
}

func newObjectCounts(phase string, pass int, object string) ObjectCounts {
	c := newStepCounts()
	return objectCounts(phase, pass, object, c)
}

func objectCounts(phase string, pass int, object string, c StepCounts) ObjectCounts {
	c.ensure()
	return ObjectCounts{Object: object, Phase: phase, Pass: pass, InputRows: c.InputRows, Loaded: c.Loaded, Already: c.Already,
		Updated: c.Updated, Unchanged: c.Unchanged, Restored: c.Restored, Deleted: c.Deleted,
		DeletionGaps: c.DeletionGaps, PendingCascades: c.PendingCascades,
		Skipped: c.Skipped, Failed: c.Failed, Remapped: c.Remapped, Unresolved: c.Unresolved, Deferred: c.Deferred,
		Warnings: c.Warnings, FirstRows: c.FirstRows, IgnoredColumns: c.IgnoredColumns, PrefixNotAdopted: c.PrefixNotAdopted}
}

// object is the counts for object in phase and pass, or nil.
func (r *Report) object(phase string, pass int, object string) *ObjectCounts {
	for i := range r.Objects {
		if o := &r.Objects[i]; o.Phase == phase && o.Pass == pass && o.Object == object {
			return o
		}
	}
	return nil
}

// ExitCode is the exit code of a complete load: 0, or 4 when a row failed
// or was skipped for a reason that loses its data, or deletions may be missing.
func (r Report) ExitCode() int {
	if d := r.Delta; d != nil && (d.ConflictsKept > 0 || d.MaybeDeleted > 0 || len(d.DeletionGaps) > 0) {
		return 4
	}
	for _, o := range r.Objects {
		if o.Warnings[codeDeletionsIncomplete] > 0 || o.Warnings[codeMaybeDeleted] > 0 {
			return 4
		}
		for code, n := range o.Skipped {
			if n > 0 && blockerSkips[code] {
				return 4
			}
		}
		for _, n := range o.Failed {
			if n > 0 {
				return 4
			}
		}
	}
	return 0
}

// countPhases are the phases whose steps count input rows per object; the
// users step and the derived phase's checkpoint step are bookkeeping.
var countPhases = []string{"records", phaseReferences, phaseDeletions, phaseFiles}

// BuildReport reads run's report from the database.
func BuildReport(ctx context.Context, db DB, run *Run) (Report, error) {
	r := newReport()
	r.Run, r.State, r.InputHash, r.SourceOrg, r.Tenant, r.ActingUser = run.ID, run.State, run.InputHash, run.SourceOrg, run.Tenant, run.ActingUser
	r.Phases = phaseStates(run)
	err := withTenant(ctx, db, run.Tenant, func(tx pgx.Tx) error {
		var started time.Time
		var finished *time.Time
		var accepted, options []byte
		if err := tx.QueryRow(ctx, "SELECT created_at,finished_at,accepted_blockers,options FROM sc_load.runs WHERE tenant_id=$1 AND id=$2",
			run.Tenant, run.ID).Scan(&started, &finished, &accepted, &options); err != nil {
			return err
		}
		r.StartedAt = started.UTC().Format(time.RFC3339)
		if finished != nil {
			r.FinishedAt = finished.UTC().Format(time.RFC3339)
		}
		if len(accepted) > 0 && accepted[0] == '{' {
			if err := json.Unmarshal(accepted, &r.AcceptedBlockers); err != nil {
				return err
			}
		}
		var opts struct {
			Verdict      string `json:"dryRunVerdict"`
			Report       string `json:"dryRunReport"`
			Delta        bool   `json:"delta"`
			Since        string `json:"since"`
			CoveredUntil string `json:"coveredUntil"`
			BaseRun      string `json:"baseRun"`
			RetryOf      string `json:"retryOf"`

			LeftOut []LeftOut `json:"metadataLeftOut"`
		}
		if err := json.Unmarshal(options, &opts); err != nil {
			return err
		}
		r.DryRun = DryRunInfo{opts.Verdict, opts.Report}
		r.MetadataLeftOut = opts.LeftOut
		created, err := r.readSteps(ctx, tx, run)
		if err != nil {
			return err
		}
		if opts.Delta {
			r.Delta = &DeltaSummary{Since: opts.Since, CoveredUntil: opts.CoveredUntil, BaseRun: opts.BaseRun, RetryOf: opts.RetryOf, DeletionGaps: []bundle.DeletionGap{}}
			if err := r.readDelta(ctx, tx); err != nil {
				return err
			}
		}
		if err := r.readCreatedUsers(ctx, tx, run, created); err != nil {
			return err
		}
		return r.readFiles(ctx, tx, run)
	})
	return r, err
}

func (r *Report) readDelta(ctx context.Context, tx pgx.Tx) error {
	d := r.Delta
	for _, o := range r.Objects {
		if o.Phase == phaseReferences {
			continue // Pass two revisits the same input.
		}
		d.Inserted += int(o.Loaded)
		d.Updated += int(o.Updated)
		d.Restored += int(o.Restored)
		d.Unchanged += int(o.Unchanged)
		d.Deleted += int(o.Deleted)
		d.DeleteNotLoaded += int(o.Skipped[codeDeleteNotLoaded])
		d.DeleteAlreadyDeleted += int(o.Skipped[codeDeleteAlreadyDeleted])
		d.ConflictsKept += int(o.Skipped[codeConflictKept])
		d.ConflictsOverwritten += int(o.Warnings[codeConflictOverwritten])
		d.MaybeDeleted += int(o.Warnings[codeMaybeDeleted])
		d.DeletionGaps = append(d.DeletionGaps, o.DeletionGaps...)
	}
	if d.ConflictsKept+d.ConflictsOverwritten == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT object,source_id,target_id,edited_at,fields,code
		FROM sc_load.row_outcomes WHERE tenant_id=$1 AND run_id=$2 AND code IN ($3,$4)
		ORDER BY object,row_no`, r.Tenant, r.Run, codeConflictKept, codeConflictOverwritten)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var c DeltaConflict
		var edited time.Time
		if err := rows.Scan(&c.Object, &c.SourceID, &c.TargetID, &edited, &c.Fields, &c.Code); err != nil {
			return err
		}
		c.EditedAt = edited.UTC().Format(time.RFC3339Nano)
		if c.Code == codeConflictKept {
			c.File = "conflicts/" + safeFileName(c.Object) + ".csv"
		}
		d.Conflicts = append(d.Conflicts, c)
	}
	return rows.Err()
}

func phaseStates(run *Run) []PhaseState {
	out := make([]PhaseState, 0, len(Phases))
	next := true
	for _, p := range Phases {
		state := "pending"
		switch {
		case run.Done(p):
			state = "complete"
		case next && run.State == "running":
			state, next = "running", false
		case next && run.State == "abandoned":
			state, next = "abandoned", false
		}
		out = append(out, PhaseState{p, state})
	}
	return out
}

// readSteps fills the counts from the run's steps and returns the users
// phase's created user IDs.
func (r *Report) readSteps(ctx context.Context, tx pgx.Tx, run *Run) (created []string, err error) {
	rows, err := tx.Query(ctx, "SELECT phase,object,pass,checkpoint,counts FROM sc_load.steps WHERE tenant_id=$1 AND run_id=$2", run.Tenant, run.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var phase, object string
		var pass int
		var checkpoint int64
		var raw []byte
		if err := rows.Scan(&phase, &object, &pass, &checkpoint, &raw); err != nil {
			return nil, err
		}
		switch {
		case phase == "users":
			var u UserCounts
			if err := json.Unmarshal(raw, &u); err != nil {
				return nil, err
			}
			created = u.CreatedUsers
			r.Users.Created, r.Users.Placeholders, r.Users.Matched, r.Users.Already, r.Users.Skipped = u.Created, u.Placeholders, u.Matched, u.Already, u.Skipped
			for k, v := range u.Codes {
				r.Users.Codes[k] += v
			}
		case phase == phaseDerived:
			r.Derived.Recomputed = checkpoint
		case slices.Contains(countPhases, phase):
			c := newStepCounts()
			if err := json.Unmarshal(raw, &c); err != nil {
				return nil, err
			}
			r.Objects = append(r.Objects, objectCounts(phase, pass, object, c))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(r.Objects, func(i, j int) bool {
		a, b := r.Objects[i], r.Objects[j]
		if pa, pb := slices.Index(Phases, a.Phase), slices.Index(Phases, b.Phase); pa != pb {
			return pa < pb
		}
		if a.Pass != b.Pass {
			return a.Pass < b.Pass
		}
		return a.Object < b.Object
	})
	return created, tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT DISTINCT e->>'object', e->>'id' FROM sc_load.steps s, jsonb_array_elements(s.counts->'derived') e
		WHERE s.tenant_id=$1 AND s.run_id IN `+ownRunsSQL("$1", "$2")+` AND s.phase IN ('records','references','deletions')) d`, run.Tenant, run.ID).Scan(&r.Derived.Deferred)
}

// readCreatedUsers lists the created users with their source IDs, in the
// order they were created.
func (r *Report) readCreatedUsers(ctx context.Context, tx pgx.Tx, run *Run, created []string) error {
	for _, id := range created {
		var source string
		err := tx.QueryRow(ctx, "SELECT source_id FROM sc_load.id_map WHERE tenant_id=$1 AND target_id=$2", run.Tenant, id).Scan(&source)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		r.Users.CreatedUsers = append(r.Users.CreatedUsers, CreatedUser{ID: id, SourceID: source})
	}
	return nil
}

// readFiles counts the file records this run loaded with a body.
func (r *Report) readFiles(ctx context.Context, tx pgx.Tx, run *Run) error {
	return tx.QueryRow(ctx, `WITH f AS (
		SELECT a.blob_sha256 AS sha FROM sc_load.id_map m JOIN public.attachments a ON a.tenant_id=m.tenant_id AND a.id=m.target_id
			WHERE m.tenant_id=$1 AND m.run_id=$2 AND m.object='Attachment' AND a.blob_sha256 IS NOT NULL
		UNION ALL
		SELECT v.blob_sha256 FROM sc_load.id_map m JOIN public.content_versions v ON v.tenant_id=m.tenant_id AND v.id=m.target_id
			WHERE m.tenant_id=$1 AND m.run_id=$2 AND m.object='ContentVersion' AND v.blob_sha256 IS NOT NULL)
		SELECT count(*), count(*)-count(DISTINCT sha),
			coalesce((SELECT sum(b.size) FROM sc_files.blobs b WHERE b.tenant_id=$1 AND b.sha256 IN (SELECT sha FROM f)),0)::bigint FROM f`,
		run.Tenant, run.ID).Scan(&r.Files.Stored, &r.Files.Deduped, &r.Files.Bytes)
}
