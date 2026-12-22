package load

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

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

// Check the rows moved under this root while the delete can still roll back.
// A kept child holds the parent. For mapped children compare the pre-delete
// stamp with the child's own last load write. Unmapped children count as
// local if created after the parent's first load and outside this tenant
// and source org's load runs. A later parent update can't hide them.
func (s *deleteStep) checkCascade(ctx context.Context, tx pgx.Tx, target string, before map[string]time.Time, out *Outcome) error {
	if s.children == "" {
		return nil
	}
	l := s.l
	rows, err := tx.Query(ctx, `SELECT b.id,b.object,m.written_at,
		EXISTS(SELECT FROM sc_load.row_outcomes r
			WHERE r.tenant_id=m.tenant_id AND r.run_id=$4 AND r.object=m.object AND r.source_id=m.source_id AND r.code=$5),
		m.target_id IS NULL AND b.created_date>p.loaded_at
			AND NOT EXISTS(SELECT FROM sc_load.runs r
				WHERE r.tenant_id=$1 AND r.source_org=$3
				AND b.created_date BETWEEN r.created_at AND coalesce(r.finished_at,statement_timestamp()))
		FROM (`+s.children+`) b
		JOIN sc_load.id_map p ON p.tenant_id=$1 AND p.source_org=$3 AND p.target_id=$2
		LEFT JOIN sc_load.id_map m ON m.tenant_id=$1 AND m.source_org=$3 AND m.target_id=b.id`,
		l.run.Tenant, target, l.run.SourceOrg, l.run.ID, codeConflictKept)
	if err != nil {
		return err
	}
	defer rows.Close()
	local := map[string]int{}
	var edited time.Time
	for rows.Next() {
		var id, object string
		var kept, createdLocally bool
		var written *time.Time
		if err := rows.Scan(&id, &object, &written, &kept, &createdLocally); err != nil {
			return err
		}
		if kept {
			out.Code = codeConflictKept
			out.Fields = []string{"IsDeleted"}
			return nil
		}
		at, noted := before[id]
		if noted && (createdLocally || written != nil && at.After(*written)) {
			local[object]++
			if at.After(edited) {
				edited = at
			}
		}
	}
	if err := rows.Err(); err != nil || len(local) == 0 {
		return err
	}
	out.TargetID, out.Fields = target, []string{"IsDeleted"}
	for _, object := range slices.Sorted(maps.Keys(local)) {
		out.Fields = append(out.Fields, fmt.Sprintf("%s:%d", object, local[object]))
	}
	if out.EditedAt == nil || out.EditedAt.Before(edited) {
		out.EditedAt = &edited
	}
	if l.opts.OnConflict != "overwrite" {
		out.Code = codeConflictKept
		return nil
	}
	out.Code = codeConflictOverwritten
	return nil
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
					tables = append(tables, "SELECT id,created_date,'"+child.Name+"' AS object FROM "+metadata.BinTableSQL(child)+" WHERE tenant_id=$1 AND delete_root=$2 AND id<>$2")
					visit(child.Name)
					break
				}
			}
		}
	}
	visit(root)
	return strings.Join(tables, " UNION ALL ")
}
