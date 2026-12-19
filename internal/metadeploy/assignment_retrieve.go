package metadeploy

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/mdapi"
)

// assignmentContent returns the stored Lead AssignmentRules file with each
// rule's <active> set to whether it runs (D76-02), so a retrieve never shows
// a rule active that does not run. The bytes are unchanged when the states
// agree. The rules are read in the tenant tx is scoped to (runRetrieve sets
// it); a rule the read does not return counts as inactive.
func assignmentContent(ctx context.Context, tx pgx.Tx, tenant string, p mdapi.FileProperties) ([]byte, error) {
	var raw []byte
	err := tx.QueryRow(ctx, "select content from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3", tenant, p.Type, p.FullName).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("missing stored component %s", p.FullName)
	}
	if err != nil {
		return nil, err
	}
	rules, err := assignment.List(ctx, tx, assignmentObject)
	if err != nil {
		return nil, err
	}
	active := make(map[string]bool, len(rules))
	for _, r := range rules {
		active[r.Name] = r.Active
	}
	return assignment.RewriteActive(raw, active), nil
}
