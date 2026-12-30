package metadeploy

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
)

// destructiveFlow decides a delete of a Flow or FlowDefinition: X-n deletes an
// inactive version (D1), a bare X every version of a flow without an active
// one, and a FlowDefinition only its stored file (G7). A version with waiting
// scheduled actions (S10) or saved screen flow runs (Plan 66, G12) stays, alone and
// with its flow.
func destructiveFlow(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	var remove func(context.Context, pgx.Tx) error
	if c.Type == "FlowDefinition" {
		st, err := s.flowState(ctx, c.FullName)
		if err != nil {
			return failure(c, err.Error())
		}
		if st.file == nil {
			return missingComponent(c)
		}
		st.file = nil
		st.settle()
		remove = func(ctx context.Context, tx pgx.Tx) error { return flow.DeleteDefinitionFile(ctx, tx, c.FullName) }
	} else {
		base, n, err := flowName(c.FullName)
		if err != nil {
			return failure(c, err.Error())
		}
		st, err := s.flowState(ctx, base)
		if err != nil {
			return failure(c, err.Error())
		}
		switch {
		case n > 0 && !st.has(n), n == 0 && len(st.versions) == 0:
			return missingComponent(c)
		case n > 0 && st.active == n:
			return failure(c, fmt.Sprintf("Version %d of flow %s is active and can't be deleted.", n, base))
		case n == 0 && st.active != 0:
			return failure(c, fmt.Sprintf("Flow %s has an active version (%d) and can't be deleted.", base, st.active))
		case st.inUse(base, n, "deleted") != "":
			return failure(c, st.inUse(base, n, "deleted"))
		case n > 0:
			delete(st.versions, n)
			st.settle()
			remove = func(ctx context.Context, tx pgx.Tx) error {
				return usedRefusal(ctx, tx, base, n, "deleted", flow.DeleteVersion(ctx, tx, base, n))
			}
		default:
			clear(st.versions)
			st.settle()
			remove = func(ctx context.Context, tx pgx.Tx) error {
				return usedRefusal(ctx, tx, base, 0, "deleted", flow.DeleteFlow(ctx, tx, base))
			}
		}
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		err := remove(ctx, tx)
		return err == nil, false, err
	}}
}
