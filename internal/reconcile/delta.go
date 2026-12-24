package reconcile

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/load"
	"salescompel/internal/records"
)

func (s *comparison) deletionGaps(ctx context.Context) error {
	for _, l := range s.in.layers {
		if l.Manifest == nil || l.Manifest.Delta == nil {
			continue
		}
		for _, gap := range l.Manifest.Delta.DeletionGaps {
			if err := s.add(ctx, gap.Object, Difference{Code: CodeDeltaDeletionsIncomplete}, false); err != nil {
				return err
			}
			note := fmt.Sprintf("%s %s: %s", gap.Object, CodeDeltaDeletionsIncomplete, gap.Reason)
			if gap.AvailableFrom != "" {
				note += " (available from " + gap.AvailableFrom + ")"
			}
			s.report.Notes = append(s.report.Notes, note)
		}
	}
	return nil
}

func (c *objectCheck) markSeen(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := c.temp.Exec(ctx, "INSERT INTO reconcile_seen SELECT unnest($1::text[]) ON CONFLICT DO NOTHING", ids)
	return err
}

// A kept edit explains only the fields the loader recorded for this row.
func (c *objectCheck) keptFields(ctx context.Context, row int64, source string) ([]string, error) {
	if c.source.Manifest == nil || c.source.Manifest.Delta == nil {
		return nil, nil
	}
	var fields []string
	err := c.temp.QueryRow(ctx, `SELECT fields FROM reconcile_outcomes
		WHERE row_no=$1 AND source_id=$2 AND code=$3 ORDER BY current_run DESC LIMIT 1`, row, source, CodeDeltaConflictKept).Scan(&fields)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return fields, err
}

// loadFailed reports whether the load recorded this outcome for the row.
func (c *objectCheck) loadFailed(ctx context.Context, row int64, source, code string) (bool, error) {
	var found bool
	err := c.temp.QueryRow(ctx, `SELECT EXISTS(SELECT FROM reconcile_outcomes
		WHERE row_no=$1 AND source_id=$2 AND code=$3)`, row, source, code).Scan(&found)
	return found, err
}

func (c *objectCheck) deletions(ctx context.Context, tx pgx.Tx, ops *records.Tx, rows []inputRow) error {
	m := load.NewIDMap(c.run)
	var ids []string
	var checks []Difference
	for _, r := range rows {
		source := sourceKey(fieldCell(c.header, r.cells, "Id"))
		if source == "" {
			return fmt.Errorf("%w: invalid deletion Id at row %d", errInvalid, r.n)
		}
		target, obj, alias, ok, err := m.LookupKind(ctx, tx, source)
		if err != nil {
			return err
		}
		d := Difference{Row: r.n, SourceID: source}
		if !ok || alias {
			d.Code = CodeDeleteNotLoaded
			if err = c.add(ctx, c.obj.Name, d, false); err != nil {
				return err
			}
			continue
		}
		if obj != c.obj.Name {
			// The load failed only this row, so the rest still reconciles.
			d.Code, d.TargetID = CodeDeltaDeleteInvalidTarget, target
			loaded, err := c.loadFailed(ctx, -r.n, source, CodeDeltaDeleteInvalidTarget)
			if err != nil {
				return err
			}
			if err = c.add(ctx, c.obj.Name, d, loaded); err != nil {
				return err
			}
			continue
		}
		d.TargetID = target
		ids = append(ids, target)
		checks = append(checks, d)
	}
	// These targets are checked here, even if a kept edit left one live.
	// Don't report the same record again as an extra in the reverse scan.
	if c.in.merged() {
		if err := c.markSeen(ctx, ids); err != nil {
			return err
		}
	}
	live, err := c.lookup(ctx, ops, ids, map[string]bool{})
	if err != nil {
		return err
	}
	for _, d := range checks {
		if row := live[d.TargetID]; row == nil || row["IsDeleted"] == true {
			continue
		}
		// Load outcomes use negative positions for the deletion CSV.
		fields, err := c.keptFields(ctx, -d.Row, d.SourceID)
		if err != nil {
			return err
		}
		d.Code, d.Fields = CodeValueDiffers, []string{"IsDeleted"}
		if slices.Contains(fields, "IsDeleted") {
			d.Code = CodeDeltaConflictKept
		}
		if err = c.add(ctx, c.obj.Name, d, false); err != nil {
			return err
		}
	}
	return nil
}
