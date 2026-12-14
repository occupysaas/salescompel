package validation

import (
	"errors"
	"testing"

	"salescompel/internal/contract"
)

func TestDeleteReferencedFieldRefused(t *testing.T) {
	tx, snap := ruleDB(t)
	for _, name := range []string{"Zed", "alpha"} {
		r := sample()
		r.Name, r.Formula, r.Active = name, "Name = 'x'", name == "Zed"
		saveRule(t, tx, snap, r)
	}
	err := GuardFieldDelete(t.Context(), tx, snap, "Account", "Name")
	var api *contract.APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Message != "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - alpha, Zed." {
		t.Fatalf("unexpected refusal %v", err)
	}
}
