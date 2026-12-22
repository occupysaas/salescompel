package reconcile

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/load"
)

// The final input selects the completed load. Keep each earlier input open
// for its own CSV headers, row numbers and binary entries.
type chainInput struct {
	final  *bundle.Input
	layers []*layer
}

type layer struct {
	*bundle.Input
	runID string
	own   []string
}

func (in *chainInput) Close() error {
	var err error
	for _, l := range in.layers {
		err = errors.Join(err, l.Close())
	}
	return err
}

func (in *chainInput) merged() bool { return len(in.layers) > 1 }

func (in *chainInput) delta() bool {
	return in.final.Manifest != nil && in.final.Manifest.Delta != nil
}

func (o Options) open() (*chainInput, error) {
	if len(o.Bases) > 0 {
		if len(o.Inputs) != 1 {
			return nil, fmt.Errorf("%w: --base requires one final delta", errInvalid)
		}
		return openChain(o.Bases, o.Inputs[0], o.Limits)
	}
	in, err := bundle.Open(o.Inputs, o.Limits)
	if err != nil {
		return nil, err
	}
	return &chainInput{final: in, layers: []*layer{{Input: in}}}, nil
}

func openChain(bases []string, delta string, lim bundle.Limits) (*chainInput, error) {
	if len(bases) == 0 {
		return nil, fmt.Errorf("%w: missing base bundle", errInvalid)
	}
	chain := &chainInput{}
	for i, path := range append(slices.Clone(bases), delta) {
		in, err := bundle.Open([]string{path}, lim)
		if err != nil {
			chain.Close()
			return nil, err
		}
		chain.layers = append(chain.layers, &layer{Input: in})
		m := in.Manifest
		switch {
		case len(in.Problems) > 0:
			err = fmt.Errorf("%w: %s", errInvalid, in.Problems[0].Code)
		case m == nil || i == 0 && m.Delta != nil:
			err = fmt.Errorf("%w: chain out of order: start with a full base bundle", errInvalid)
		case i > 0 && (m.Delta == nil || m.Delta.Base == nil || m.Delta.Base.ManifestSHA256 != chain.final.ManifestSHA256):
			err = fmt.Errorf("%w: chain out of order: bundle created %s does not continue the bundle created %s", errInvalid, m.CreatedAt, chain.final.Manifest.CreatedAt)
		}
		if err != nil {
			chain.Close()
			return nil, err
		}
		chain.final = in
	}
	return chain, nil
}

// A refusal or kept conflict belongs to the bundle that supplied the row.
// Row numbers alone repeat across the chain. Walk back from the final run:
// find each earlier layer by its manifest hash, or else by the baseRun the
// next layer's load recorded (a base loaded before Plan 84 has no hash). A
// layer with no run gives exit 5 instead of dropping its outcomes silently.
func (s *comparison) selectRuns(ctx context.Context) error {
	next := s.run.ID
	for i := len(s.in.layers) - 1; i >= 0; i-- {
		l := s.in.layers[i]
		l.runID = s.run.ID
		if l.Input != s.in.final {
			id, err := s.earlierRun(ctx, l, next)
			if err != nil {
				return err
			}
			l.runID = id
		}
		next = l.runID
		var err error
		l.own, err = load.OwnRunIDs(ctx, s.temp, &load.Run{Tenant: s.run.Tenant, ID: l.runID})
		if err != nil {
			return err
		}
		if err := s.retriedRuns(ctx, l); err != nil {
			return err
		}
	}
	return nil
}

// retriedRuns adds the runs an --on-conflict overwrite retry continues (its
// retryOf chain). The retry covers kept rows only, so the first run's failed
// and skipped rows still explain differences. Outcomes of the layer's own
// run rank first (current_run).
func (s *comparison) retriedRuns(ctx context.Context, l *layer) error {
	for id := l.runID; ; {
		var prev string
		err := s.temp.QueryRow(ctx, `SELECT coalesce(options->>'retryOf','') FROM sc_load.runs WHERE tenant_id=$1 AND id=$2`, s.run.Tenant, id).Scan(&prev)
		if err != nil || prev == "" || slices.Contains(l.own, prev) {
			return err
		}
		more, err := load.OwnRunIDs(ctx, s.temp, &load.Run{Tenant: s.run.Tenant, ID: prev})
		if err != nil {
			return err
		}
		for _, run := range more {
			if !slices.Contains(l.own, run) {
				l.own = append(l.own, run)
			}
		}
		id = prev
	}
}

func (s *comparison) earlierRun(ctx context.Context, l *layer, next string) (string, error) {
	var id string
	err := s.temp.QueryRow(ctx, `SELECT id FROM sc_load.runs WHERE tenant_id=$1 AND source_org=$2
		AND state='complete' AND options->>'manifestSha256'=$3 AND finished_at<=$4
		ORDER BY finished_at DESC,id DESC LIMIT 1`, s.run.Tenant, s.run.SourceOrg, l.ManifestSHA256, s.report.ReferenceTime).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.temp.QueryRow(ctx, `SELECT b.id FROM sc_load.runs r JOIN sc_load.runs b
			ON b.tenant_id=r.tenant_id AND b.id=r.options->>'baseRun'
			WHERE r.tenant_id=$1 AND r.id=$2 AND b.source_org=$3 AND b.state='complete'`, s.run.Tenant, next, s.run.SourceOrg).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("%w: no completed load for the bundle created %s", ErrNothingToCompare, l.Manifest.CreatedAt)
	}
	return id, err
}

type objectPart struct {
	*bundle.ObjectFile
	source  *layer
	deleted bool
	header  []string
	latest  map[string]position
}

type position struct {
	part *objectPart
	row  int
}

func (in *chainInput) objects() map[string][]*objectPart {
	objects := map[string][]*objectPart{}
	names := map[string]string{}
	for _, l := range in.layers {
		add := func(f *bundle.ObjectFile, deleted bool) {
			key := strings.ToLower(f.Name)
			if names[key] == "" {
				names[key] = f.Name
			}
			name := names[key]
			objects[name] = append(objects[name], &objectPart{ObjectFile: f, source: l, deleted: deleted})
		}
		for _, f := range l.Objects {
			add(f, false)
		}
		if l.Manifest != nil && l.Manifest.Delta != nil {
			for _, f := range l.Deleted {
				add(f, true)
			}
		}
	}
	return objects
}

// Index only the changed IDs for one object. A later data row can restore
// an earlier deletion. Within a bundle the loader applies deletions last.
func (in *chainInput) prepare(ctx context.Context, parts []*objectPart) error {
	latest := map[string]position{}
	for _, p := range parts {
		header, problems := p.Header()
		if len(problems) > 0 {
			return fmt.Errorf("%w: %s", errInvalid, problems[0].Code)
		}
		p.header = header
		if !in.merged() {
			continue
		}
		p.latest = latest
		if p.source == in.layers[0] {
			continue
		}
		problems, err := p.ObjectFile.Rows(func(n int, cells []string) error {
			if key := sourceKey(fieldCell(header, cells, "Id")); key != "" {
				latest[key] = position{p, n}
			}
			return ctx.Err()
		})
		if err != nil {
			return err
		}
		if len(problems) > 0 {
			return fmt.Errorf("%w: %s", errInvalid, problems[0].Code)
		}
	}
	return nil
}

func (p *objectPart) Rows(fn func(int, []string) error) ([]bundle.Problem, error) {
	if p.latest == nil {
		return p.ObjectFile.Rows(fn)
	}
	return p.ObjectFile.Rows(func(n int, cells []string) error {
		key := sourceKey(fieldCell(p.header, cells, "Id"))
		if last, ok := p.latest[key]; ok && last != (position{p, n}) {
			return nil
		}
		return fn(n, cells)
	})
}
