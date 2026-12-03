package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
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
		if !errors.As(err, &api) || api.Status != 400 || api.Code != "CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY" || api.Message != "entity type cannot be "+map[string]string{"create": "inserted", "update": "updated", "upsert": "updated", "delete": "deleted"}[op]+": Opportunity History" {
			t.Fatal(op, err)
		}
	}
	// Hidden history preserves the existing unknown-object security response.
	p.Perms = policy.Permissions{}
	if _, err := writeAccess(p, "OpportunityHistory", "create", nil); err != errObjectNotFound {
		t.Fatal(err)
	}
}

// An unknown mapping must fail before any history INSERT is attempted.
type historyWriteProbe struct {
	database
	wrote bool
}

func (db *historyWriteProbe) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	db.wrote = true
	return pgconn.CommandTag{}, nil
}
func TestOpportunityHistoryUnknownCategoryDoesNotWrite(t *testing.T) {
	db := &historyWriteProbe{}
	err := opportunityAfter(context.Background(), db, Principal{}, "create", "006", nil, map[string]any{"ForecastCategoryName": "Unmapped"})
	var api *APIError
	if !errors.As(err, &api) || api.Status < 500 || api.Status > 599 {
		t.Errorf("expected internal error, got %v", err)
	}
	if db.wrote {
		t.Error("attempted history write with an unmapped category")
	}
}

func TestOpportunityHistoryCategoryMapping(t *testing.T) {
	for _, tc := range []struct{ input, code string }{
		{"Pipeline", "Pipeline"}, {"Best Case", "BestCase"}, {"Commit", "Forecast"}, {"Closed", "Closed"}, {"Omitted", "Omitted"},
	} {
		got, err := historyCategory(tc.input)
		if err != nil || got != tc.code {
			t.Fatalf("%q: %q, %v", tc.input, got, err)
		}
	}
	for _, input := range []string{"", "Unmapped", "BestCase", "Forecast"} {
		got, err := historyCategory(input)
		var api *APIError
		if got != "" || !errors.As(err, &api) || api.Status < 500 || api.Status > 599 {
			t.Fatalf("%q: %q, %v", input, got, err)
		}
	}
}

func TestOpportunityProbabilityRange(t *testing.T) {
	for _, value := range []string{"-1", "101", "-5", "150", "999", "0", "100"} {
		err := opportunityBefore(context.Background(), nil, Principal{}, "update", "006", map[string]any{"Probability": value})
		if value == "0" || value == "100" {
			if err != nil {
				t.Fatal(value, err)
			}
			continue
		}
		var api *APIError
		if !errors.As(err, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Message != "Probability must be between 0 and 100: Probability (%)" || len(api.Fields) != 1 || api.Fields[0] != "Probability" {
			t.Errorf("%s: %v", value, err)
		}
	}
}

func TestOpportunityProbabilityValidationOverflow(t *testing.T) {
	p := Principal{Catalog: &metadata.Snapshot{Objects: metadata.OpportunityObjects()}, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	_, err := hookedWrite(context.Background(), nil, p, "create", "Opportunity", "", map[string]any{"Name": "Range", "CloseDate": "2030-12-31", "StageName": "Qualify", "Probability": "1000"})
	var api *APIError
	if !errors.As(err, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Message != "Probability must be between 0 and 100: Probability (%)" {
		t.Fatal(err)
	}
}

func TestValidationReadOnlyMessage(t *testing.T) {
	objects := []metadata.Object{{Name: "Widget__c", Fields: []metadata.Field{{Name: "Alpha__c"}, {Name: "Zulu__c"}}}}
	p := Principal{Catalog: &metadata.Snapshot{Objects: objects}, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	for _, create := range []bool{true, false} {
		err := Validate(p, "Widget__c", map[string]any{"Zulu__c": true, "Alpha__c": true}, create)
		var api *APIError
		if !errors.As(err, &api) || api.Code != "INVALID_FIELD_FOR_INSERT_UPDATE" || api.Message != "Unable to create/update fields: Alpha__c. Please check the security settings of this field and verify that it is read/write for your profile or permission set." || len(api.Fields) != 1 || api.Fields[0] != "Alpha__c" {
			t.Fatal(err)
		}
	}
}
