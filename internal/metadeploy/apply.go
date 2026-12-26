package metadeploy

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"slices"
)

func (e *Engine) apply(ctx context.Context, j job, ops []operation, r *mdapi.DeployResult) error {
	return metadata.OwnerTx(ctx, e.Pool, j.tenant, func(tx pgx.Tx) error {
		// OwnerTx holds the revision lock; the credential lock comes second,
		// once, before any write. The conversion of rows stored before Plan
		// 104 (convertTenant) takes the two in this same order.
		if err := lockCredentials(ctx, tx, j.tenant, ops); err != nil {
			return err
		}
		for _, op := range ops {
			changed, created, err := op.step.Apply(ctx, tx)
			if err != nil {
				var api *contract.APIError
				// A flow's write gives one only when a save queued an action after validation;
				// a credential's when no key seals its password (Plan 104).
				if (op.deletion || op.c.Type == "Flow" || credentialType(op.c.Type)) && errors.As(err, &api) {
					m := r.Details.ComponentSuccesses[op.index]
					m.Success = false
					m.ProblemType = "Error"
					m.Problem = api.Message
					r.Details.ComponentFailures = append(r.Details.ComponentFailures, m)
					r.Details.ComponentSuccesses = slices.Delete(r.Details.ComponentSuccesses, op.index, op.index+1)
					*r.NumberComponentErrors = len(r.Details.ComponentFailures)
					return errors.New(api.Message)
				}
				return err
			}
			if op.c.Type == "CustomObject" {
				if err := indexChildren(ctx, tx, j, op); err != nil {
					return err
				}
			}
			m := &r.Details.ComponentSuccesses[op.index]
			m.Changed = changed
			m.Created = created
			m.Deleted = op.deletion
			if op.deletion {
				_, err = tx.Exec(ctx, "delete from sc_setup.metadata_remainders where tenant_id=$1 and type=$2 and full_name=$3", j.tenant, op.c.Type, op.c.FullName)
				if err == nil && op.c.Type == "CustomObject" {
					// A deleted object takes its fields' and record types' stored text with it.
					_, err = tx.Exec(ctx, "delete from sc_setup.metadata_remainders where tenant_id=$1 and type in ('CustomField','RecordType') and starts_with(full_name,$2)", j.tenant, op.c.FullName+".")
				}
			} else if op.xml != "" {
				_, err = tx.Exec(ctx, `insert into sc_setup.metadata_remainders values($1,$2,$3,$4) on conflict(tenant_id,type,full_name) do update set xml=excluded.xml where metadata_remainders.xml<>excluded.xml`, j.tenant, op.c.Type, op.c.FullName, op.xml)
			}
			if err != nil {
				return err
			}
		}
		if err := recheckLaunches(ctx, tx, ops); err != nil {
			return err
		}
		if err := recheckAssignment(ctx, tx, j.tenant, ops); err != nil {
			return err
		}
		if err := applyTerritories(ctx, tx, j.tenant, ops); err != nil {
			return err
		}
		if err := recheckWorkflow(ctx, tx, j.tenant); err != nil {
			return err
		}
		if err := metadata.BumpRevisionTx(ctx, tx, j.tenant); err != nil {
			return err
		}
		return e.finish(ctx, tx, j, *r)
	})
}
