package records

import (
	"errors"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"testing"
)

func TestOpportunityHistoryWriteAccess(t *testing.T) {
	snapshot := metadata.Snapshot{Objects: metadata.OpportunityObjects()}
	p := Principal{Catalog: &snapshot, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	for _, op := range []string{"create", "update", "upsert", "delete"} {
		_, err := writeAccess(p, "OpportunityHistory", op, nil)
		var api *APIError
		if !errors.As(err, &api) || api.Status != 400 || api.Code != "INVALID_TYPE_FOR_OPERATION" || api.Message != "OpportunityHistory does not support client writes" {
			t.Fatal(op, err)
		}
	}
	// Hidden history preserves the existing unknown-object security response.
	p.Perms = policy.Permissions{}
	if _, err := writeAccess(p, "OpportunityHistory", "create", nil); err != errObjectNotFound {
		t.Fatal(err)
	}
}
