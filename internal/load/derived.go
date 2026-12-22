package load

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
)

const (
	phaseDerived = "derived"
	// derivedChunk is the parents recomputed per transaction (constraints,
	// "Defaults": chunk 200).
	derivedChunk = 200
	// derivedStep is the one step the phase keeps its checkpoint in; the
	// checkpoint counts the parents done, in derivedParents order.
	derivedStep = "*"
)

// runDerived runs the derived phase (spec "Side effects"): the parents the
// records, references and deletions steps recorded in their counts have their derived
// values (campaign totals, opportunity and quote line totals) recomputed
// once each, in chunks of 200 that commit with their checkpoint. A rerun
// resumes after the checkpoint; a completed phase isn't run again.
func (l *Loader) runDerived(ctx context.Context) error {
	if l.run.Done(phaseDerived) {
		return nil
	}
	if err := l.resolveActor(ctx); err != nil {
		return err
	}
	parents, err := l.derivedParents(ctx)
	if err != nil {
		return err
	}
	checkpoint, counts, done, _, err := l.readStepAt(ctx, phaseDerived, 1, derivedStep)
	if err != nil {
		return err
	}
	for !done {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := int(checkpoint)
		for end < len(parents) && end-int(checkpoint) < derivedChunk && parents[end].Object == parents[checkpoint].Object {
			end++
		}
		var ids []string
		for _, p := range parents[checkpoint:end] {
			ids = append(ids, p.ID)
		}
		done = end >= len(parents)
		next := counts.clone()
		next.InputRows = int64(end)
		err := l.records.Within(ctx, l.principal(), func(tx pgx.Tx, ops *records.Tx) error {
			if len(ids) > 0 {
				object := parents[checkpoint].Object
				if err := ops.RecomputeDerived(ctx, object, ids); err != nil {
					return err
				}
				if err := l.touchDerived(ctx, tx, object, ids); err != nil {
					return err
				}
			}
			return l.saveStepAt(ctx, tx, phaseDerived, 1, derivedStep, int64(end), next, done, nil)
		})
		if err != nil {
			return fmt.Errorf("derived: %w", err)
		}
		checkpoint, counts = int64(end), next
		if len(ids) > 0 && l.opts.Progress != nil {
			fmt.Fprintf(l.opts.Progress, "derived %s: %d parents committed\n", parents[end-1].Object, end)
		}
	}
	return withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		return l.run.CompletePhase(ctx, tx, phaseDerived)
	})
}

// touchDerived follows the rows RecomputeDerived actually wrote. A roll-up
// with an unchanged value must not hide a previous SalesCompel edit.
func (l *Loader) touchDerived(ctx context.Context, tx pgx.Tx, object string, ids []string) error {
	var sql string
	switch object {
	case "Campaign", "Quote":
		return l.idMap().Touch(ctx, tx, ids...)
	case "Opportunity":
		// A changed line total also recounts the opportunity's campaign.
		sql = `SELECT DISTINCT c.id FROM public.opportunities o
			JOIN public.campaigns c ON c.tenant_id=o.tenant_id AND c.id=o.campaign_id
			WHERE o.tenant_id=$1 AND o.id=ANY($2) AND c.system_modstamp=now()`
	default:
		var schema, table string
		err := tx.QueryRow(ctx, `SELECT physical_schema,physical_table FROM sc_catalog.objects
			WHERE tenant_id=$1 AND api_name=$2`, l.run.Tenant, object).Scan(&schema, &table)
		if err != nil {
			return err
		}
		sql = "SELECT id FROM " + pgx.Identifier{schema, table}.Sanitize() +
			" WHERE tenant_id=$1 AND id=ANY($2) AND system_modstamp=now()"
	}
	rows, err := tx.Query(ctx, sql, l.run.Tenant, ids)
	if err != nil {
		return err
	}
	written, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if object == "Opportunity" {
		written = append(written, ids...)
	}
	return l.idMap().Touch(ctx, tx, written...)
}

// derivedParents is every parent a records, references or deletions chunk of this run,
// or of an abandoned run it takes over (ownRunsSQL), recorded, each once,
// ordered by object then ID so a rerun walks the same list.
func (l *Loader) derivedParents(ctx context.Context) ([]DerivedParent, error) {
	var out []DerivedParent
	err := withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT e->>'object', e->>'id' FROM sc_load.steps s, jsonb_array_elements(s.counts->'derived') e
			WHERE s.tenant_id=$1 AND s.run_id IN `+ownRunsSQL("$1", "$2")+` AND s.phase IN ('records','references','deletions') ORDER BY 1,2`, l.run.Tenant, l.run.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p DerivedParent
			if err := rows.Scan(&p.Object, &p.ID); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}
