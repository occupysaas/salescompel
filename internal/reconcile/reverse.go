package reconcile

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

func (c *objectCheck) reverse(ctx context.Context) error {
	if c.run == nil || c.in.merged() {
		return c.reverseLive(ctx)
	}
	after := ""
	for {
		rows, err := c.temp.Query(ctx, `SELECT source_id,target_id FROM sc_load.id_map m
WHERE tenant_id=$1 AND source_org=$2 AND object=$3 AND source_id>$4
AND NOT EXISTS(SELECT FROM reconcile_seen WHERE id=m.source_id)
ORDER BY source_id LIMIT $5`, c.o.Tenant, c.run.SourceOrg, c.obj.Name, after, c.o.Chunk)
		if err != nil {
			return err
		}
		type pair struct{ Source, Target string }
		batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pair])
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		err = c.rb.Within(ctx, c.actor, func(_ pgx.Tx, ops *records.Tx) error {
			ids := make([]string, 0, len(batch))
			for _, p := range batch {
				ids = append(ids, p.Target)
			}
			live, err := c.lookup(ctx, ops, ids, map[string]bool{})
			if err != nil {
				return err
			}
			for _, p := range batch {
				r := live[p.Target]
				if c.obj.Name == "Pricebook2" && r["IsStandard"] == true {
					continue
				}
				code := CodeOtherInput
				if r == nil {
					code = CodeRecordMissing
				} else if r["IsDeleted"] == true {
					code = CodeDeletedAfterLoad
				}
				c.report.result(c.obj.Name).Extras++
				if err = c.add(ctx, c.obj.Name, Difference{SourceID: p.Source, TargetID: p.Target, Code: code}, false); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		after = batch[len(batch)-1].Source
	}
}

func (c *objectCheck) runSourceOrg() string {
	if c.run == nil {
		return ""
	}
	return c.run.SourceOrg
}

// A chain describes all live targets of each compared object. Scanning the
// ID map alone would miss records created in the tenant between loads.
func (c *objectCheck) reverseLive(ctx context.Context) error {
	fields := "Id"
	if _, err := c.cat.Field(c.obj.Name, "SystemModstamp"); c.run == nil && err == nil {
		fields += ",SystemModstamp"
	}
	if c.run != nil && c.obj.Name == "Pricebook2" {
		fields += ",IsStandard"
	}
	where := ""
	if c.run != nil && c.obj.Name == "PermissionSetAssignment" {
		// SalesCompel assigns a profile's own set itself.
		where = " WHERE PermissionSet.IsOwnedByProfile = false"
	}
	return c.rb.Within(ctx, c.actor, func(_ pgx.Tx, ops *records.Tx) error {
		return ops.QueryEach(ctx, "SELECT "+fields+" FROM "+c.obj.Name+where, false, c.o.Chunk, func(_ []soql.BoundColumn, b []map[string]any) error {
			if len(b) == 0 {
				return nil
			}
			var ids []string
			for _, r := range b {
				id, ok := r["Id"].(string)
				if !ok {
					return fmt.Errorf("unexpected Id type for %s", c.obj.Name)
				}
				ids = append(ids, id)
			}
			// The id_map scan of a full reconcile never sees another source
			// org's records, so skip them here too
			// (export mode has no load run and keeps every live record).
			rows, err := c.temp.Query(ctx, `SELECT id FROM unnest($1::text[]) id WHERE NOT EXISTS(SELECT FROM reconcile_seen s WHERE s.id=id.id)
				AND ($4='' OR NOT EXISTS(SELECT FROM sc_load.id_map m WHERE m.tenant_id=$2 AND m.object=$3 AND m.target_id=id.id AND m.source_org<>$4))`,
				ids, c.o.Tenant, c.obj.Name, c.runSourceOrg())
			if err != nil {
				return err
			}
			missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			extra := map[string]bool{}
			for _, id := range missing {
				extra[id] = true
			}
			for i, r := range b {
				id := ids[i]
				if !extra[id] || r["IsStandard"] == true {
					continue
				}
				code := CodeRecordNotExported
				if c.run == nil && !stamp(r).Before(c.report.ReferenceTime.Truncate(time.Second)) {
					code = CodeChangedAfterExport
				}
				c.report.result(c.obj.Name).Extras++
				if err = c.add(ctx, c.obj.Name, Difference{TargetID: id, Code: code}, false); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// neverExported reports the catalog objects an export never holds, so their
// absence from the input is no difference. Share rows are derived from
// sharing rules and are neither exported nor loaded (G46-08); the export user
// cannot list them. The recently viewed list is the running user's. The flow
// views are metadata, not data, and FlowVersionView can't be queried without
// a filter. Assignment rules (Plan 76) and email templates (Plan 79) are
// metadata too.
func neverExported(obj metadata.Object) bool {
	return !obj.Queryable || metadata.IsShareObject(obj.Name) || strings.EqualFold(obj.Name, metadata.RecentlyViewedObject) || metadata.IsFlowView(obj.Name) ||
		strings.EqualFold(obj.Name, metadata.AssignmentRuleObject) || strings.EqualFold(obj.Name, "EmailTemplate")
}

func (s *comparison) missingObjects(ctx context.Context) error {
	seen := map[string]bool{}
	for name := range s.in.final.Objects {
		seen[strings.ToLower(name)] = true
	}
	for _, v := range s.in.final.Manifest.Inaccessible {
		if v.Field == "" && (v.Area == "" || v.Area == "data") {
			seen[strings.ToLower(v.Object)] = true
		}
	}
	return s.rb.Within(ctx, s.actor, func(_ pgx.Tx, ops *records.Tx) error {
		for _, obj := range s.cat.Objects {
			if seen[strings.ToLower(obj.Name)] || neverExported(obj) {
				continue
			}
			err := ops.QueryEach(ctx, "SELECT Id FROM "+obj.Name+" LIMIT 1", false, 1, func(_ []soql.BoundColumn, b []map[string]any) error {
				if len(b) > 0 {
					return s.add(ctx, obj.Name, Difference{Code: CodeObjectNotExported}, false)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}
