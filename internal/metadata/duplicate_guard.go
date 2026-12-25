package metadata

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/mdapi"
)

// GuardRuleFieldDelete protects a field that a deployed matching rule
// compares or a duplicate rule maps: without it the rule would find nothing
// and nobody would be told (Plan 77).
func GuardRuleFieldDelete(ctx context.Context, tx pgx.Tx, tenant, object, field string) error {
	rows, err := tx.Query(ctx, `SELECT type,full_name,content FROM sc_setup.metadata_components
 WHERE tenant_id=$1 AND type IN ('MatchingRule','MatchingRules','DuplicateRule') ORDER BY type,full_name`, tenant)
	if err != nil {
		return err
	}
	type component struct {
		Type, FullName string
		Content        []byte
	}
	stored, err := pgx.CollectRows(rows, pgx.RowToStructByPos[component])
	if err != nil {
		return err
	}
	for _, c := range stored {
		n, err := mdapi.ParseTree(c.FullName, c.Content)
		if err != nil {
			continue // it can't be read, so it checks no save
		}
		owner, _, _ := strings.Cut(c.FullName, ".")
		if !strings.EqualFold(owner, object) {
			continue
		}
		for _, child := range n.Children {
			switch {
			case c.Type != "DuplicateRule" && child.Name == "matchingRules":
				for _, item := range child.Children {
					if item.Name == "matchingRuleItems" && strings.EqualFold(item.Value("fieldName"), field) {
						return fmt.Errorf("cannot delete %s.%s while matching rule %s.%s uses it", object, field, owner, child.Value("fullName"))
					}
				}
			case c.Type == "DuplicateRule" && child.Name == "duplicateRuleMatchRules":
				mapping := child.Child("objectMapping")
				if mapping == nil {
					continue
				}
				for _, f := range mapping.Children {
					if strings.EqualFold(f.Value("inputField"), field) {
						return fmt.Errorf("cannot delete %s.%s while duplicate rule %s uses it", object, field, c.FullName)
					}
				}
			}
		}
	}
	return nil
}

// deleteRuleComponents removes a deleted object's duplicate and matching
// rules.
func deleteRuleComponents(ctx context.Context, tx pgx.Tx, tenant, object string) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_setup.metadata_components WHERE tenant_id=$1
 AND (type IN ('MatchingRule','MatchingRules') AND lower(full_name)=lower($2)
   OR type='DuplicateRule' AND lower(split_part(full_name,'.',1))=lower($2))`, tenant, object)
	return err
}

// guardFieldUse refuses to delete a field that a territory rule, a matching or
// duplicate rule or a roll-up summary still reads.
func guardFieldUse(ctx context.Context, tx pgx.Tx, tenant string, snapshot Snapshot, object, field string) error {
	if e := GuardTerritoryFieldDelete(ctx, tx, tenant, object, field); e != nil {
		return e
	}
	if e := GuardRuleFieldDelete(ctx, tx, tenant, object, field); e != nil {
		return e
	}
	return GuardRollupFieldDelete(snapshot, object, field)
}
