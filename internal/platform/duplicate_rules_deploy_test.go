package platform

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
)

// A matching rules file that holds only some of an object's rules leaves the
// others in place, and a field that a rule uses can't be deleted.
func TestDeployedMatchingRulesMergeAndGuardFields(t *testing.T) {
	f := newReadFixture(t) // the fixture account has Compat_Text__c "secret" and no phone
	f.deployRules(map[string]string{"matchingRules/Account.matchingRule": textMatching, "duplicateRules/Account.Text.duplicateRule": textRule("Block", "Block", "EnforceSharingRules")})
	other := `<MatchingRules><matchingRules><fullName>Other_Match</fullName><label>Other</label>` +
		`<matchingRuleItems><fieldName>Name</fieldName><matchingMethod>Exact</matchingMethod></matchingRuleItems>` +
		`<ruleStatus>Active</ruleStatus></matchingRules></MatchingRules>`
	f.deployRules(map[string]string{"matchingRules/Account.matchingRule": other})

	code, out := f.call("POST", "sobjects/Account", `{"Name":"Copy","Compat_Text__c":"secret"}`, nil)
	duplicate(t, code, out)

	// Built-in fields such as Compat_Text__c can't be deleted at all, so the
	// guard needs a custom one.
	owner := func(run func(tx pgx.Tx) error) error { return metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, run) }
	if err := owner(func(tx pgx.Tx) error {
		_, err := metadata.CreateFieldTx(t.Context(), tx, f.tenant, metadata.FieldInput{Object: "Account", Name: "Region__c", Label: "Region", Type: "Text", Length: 40})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.deployRules(map[string]string{"matchingRules/Account.matchingRule": strings.NewReplacer("Other_Match", "Region_Match", "<fieldName>Name<", "<fieldName>Region__c<").Replace(other)})
	err := owner(func(tx pgx.Tx) error {
		return metadata.DeleteFieldTx(t.Context(), tx, f.tenant, "Account", "Region__c")
	})
	if err == nil || !strings.Contains(err.Error(), "matching rule Account.Region_Match") {
		t.Fatal(err)
	}
}
