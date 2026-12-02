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
		if !errors.As(err, &api) || api.Code != "NUMBER_OUTSIDE_VALID_RANGE" || len(api.Fields) != 1 || api.Fields[0] != "Probability" {
			t.Errorf("%s: %v", value, err)
		}
	}
}
