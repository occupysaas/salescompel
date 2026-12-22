package load

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/metadata"
)

// A child listed with its parent belongs to the parent's recycle-bin root.
// Keep its row number durable until the parent's delete commits. If the
// parent was kept or failed, the child still needs its own delete.
const kindPendingCascade = "pending-cascade"

func (s *deleteStep) cascadeParents(ctx context.Context, files map[string]*bundle.ObjectFile) error {
	s.parentIDs = map[string]bool{}
	seen := map[string]bool{}
	for _, f := range s.object.Fields {
		if f.Options.DeleteBehavior != "Cascade" {
			continue
		}
		for _, name := range f.ReferenceTo {
			file := files[name]
			if file == nil {
				continue
			}
			if col := (pgx.Identifier{f.Column}).Sanitize(); !slices.Contains(s.parentCols, col) {
				s.parentCols = append(s.parentCols, col)
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			if err := eachRow(file, func(_ int, row map[string]string) error {
				if id, ok := mapKey(strings.TrimSpace(row["id"])); ok {
					s.parentIDs[id] = true
				}
				return ctx.Err()
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *deleteStep) listedParent(ctx context.Context, tx pgx.Tx, target string) (bool, error) {
	run := s.l.run
	rows, err := tx.Query(ctx, `SELECT m.source_id FROM `+s.object.TableSQL()+` c
  JOIN sc_load.id_map m ON m.tenant_id=c.tenant_id AND m.target_id IN (c.`+strings.Join(s.parentCols, ",c.")+`)
  WHERE c.tenant_id=$1 AND c.id=$2 AND m.source_org=$3`, run.Tenant, target, run.SourceOrg)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return false, err
		}
		if s.parentIDs[id] {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *deleteStep) finishCascades(ctx context.Context) error {
	l := s.l
	after := int64(0)
	for s.counts.PendingCascades > 0 {
		var outs []Outcome
		err := withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT row_no,source_id FROM sc_load.row_outcomes
				WHERE tenant_id=$1 AND run_id=$2 AND object=$3 AND outcome=$4 AND row_no<$5
				ORDER BY row_no DESC LIMIT $6`, l.run.Tenant, l.run.ID, s.object.Name, kindPendingCascade, after, l.chunkSize())
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var out Outcome
				if err := rows.Scan(&out.Row, &out.SourceID); err != nil {
					return err
				}
				outs = append(outs, out)
			}
			return rows.Err()
		})
		if err != nil {
			return err
		}
		if len(outs) == 0 {
			return fmt.Errorf("%s: missing pending deletion outcomes", s.object.Name)
		}
		if err := s.commit(ctx, outs, true, true); err != nil {
			return err
		}
		after = outs[len(outs)-1].Row
	}
	return nil
}

// A parent's cascade must not silently undo a kept conflict. Inspect the
// rows actually moved under this root, while the delete can still roll back.
func (s *deleteStep) checkCascade(ctx context.Context, tx pgx.Tx, target string, out *Outcome) error {
	if s.children == "" {
		return nil
	}
	l := s.l
	rows, err := tx.Query(ctx, `SELECT m.target_id, EXISTS(SELECT FROM sc_load.row_outcomes r
		WHERE r.tenant_id=m.tenant_id AND r.run_id=$4 AND r.object=m.object AND r.source_id=m.source_id AND r.code=$5)
		FROM (`+s.children+`) b JOIN sc_load.id_map m ON m.target_id=b.id
		WHERE m.tenant_id=$1 AND m.source_org=$3`, l.run.Tenant, target, l.run.SourceOrg, l.run.ID, codeConflictKept)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		var kept bool
		if err := rows.Scan(&id, &kept); err != nil {
			return err
		}
		if kept {
			out.Code = codeConflictKept
			out.Fields = []string{"IsDeleted"}
			return nil
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return l.idMap().Touch(ctx, tx, ids...)
}

func cascadeTables(cat metadata.Snapshot, root string) string {
	seen := map[string]bool{}
	var tables []string
	var visit func(string)
	visit = func(parent string) {
		for _, child := range cat.Objects {
			if seen[child.Name] || !metadata.Recyclable(child) {
				continue
			}
			for _, f := range child.Fields {
				if f.Options.DeleteBehavior == "Cascade" && allows(f, parent) {
					seen[child.Name] = true
					tables = append(tables, "SELECT id FROM "+metadata.BinTableSQL(child)+" WHERE tenant_id=$1 AND delete_root=$2 AND id<>$2")
					visit(child.Name)
					break
				}
			}
		}
	}
	visit(root)
	return strings.Join(tables, " UNION ALL ")
}
