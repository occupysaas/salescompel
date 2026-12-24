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

	err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		return metadata.DeleteFieldTx(t.Context(), tx, f.tenant, "Account", "Compat_Text__c")
	})
	if err == nil || !strings.Contains(err.Error(), "matching rule Account.Text_Match") {
		t.Fatal(err)
	}
}
