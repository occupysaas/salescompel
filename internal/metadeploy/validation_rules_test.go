package metadeploy

import (
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"os"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
	"strings"
	"testing"
)

type ruleObservation struct {
	ID      string
	Request struct{ Path, Body string }
	Body    struct {
		ComponentFailures []mdapi.DeployMessage
		ValidationRules   []string
		MidOrderXML       string
	}
	Rules []validation.Rule
}

func ruleObservations(t *testing.T) []ruleObservation {
	t.Helper()
	b, err := os.ReadFile("../validation/testdata/observed.json")
	if err != nil {
		t.Fatal(err)
	}
	// Other operations in the corpus have different body shapes.
	var corpus struct{ Cases []json.RawMessage }
	if err = json.Unmarshal(b, &corpus); err != nil {
		t.Fatal(err)
	}
	var out []ruleObservation
	for _, raw := range corpus.Cases {
		var header struct{ ID string }
		if err = json.Unmarshal(raw, &header); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(header.ID, "deploy-") && header.ID != "retrieve-order" {
			continue
		}
		var c ruleObservation
		if err = json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

const ruleCount = "select count(*) from sc_catalog.validation_rules where tenant_id=$1"

func embeddedRule(name string) string {
	return "<validationRules><fullName>" + name + "</fullName><active>true</active><errorConditionFormula>ISNEW()</errorConditionFormula><errorMessage>New</errorMessage></validationRules>"
}
func (f fixture) deployRule(name string) {
	f.t.Helper()
	r := f.files(map[string]string{"objects/Contact.object": "<CustomObject>" + embeddedRule(name) + "</CustomObject>"})
	if !r.Success {
		f.t.Fatal(r.ErrorMessage, r.Details)
	}
}
func TestDeployCreatesRules(t *testing.T) {
	f := setup(t)
	f.deployRule("First")
	if f.count(ruleCount) != 1 {
		t.Fatal("missing rule")
	}
}
func TestDeployIsAdditive(t *testing.T) {
	f := setup(t)
	f.deployRule("First")
	f.deployRule("Second")
	if f.count(ruleCount) != 2 {
		t.Fatal("expected both rules")
	}
}
func TestDestructiveDeletesRule(t *testing.T) {
	f := setup(t)
	f.deployRule("First")
	for i := range 2 {
		r := f.destroy("ValidationRule", "Contact.First")
		if i == 1 {
			m := r.Details.ComponentSuccesses[0]
			if m.ProblemType != "Warning" || m.Problem != "No ValidationRule named: Contact.First found" || m.Deleted || *r.NumberComponentsDeployed != 0 {
				t.Fatal(m)
			}
		}
		if !r.Success || f.count(ruleCount) != 0 {
			t.Fatal(r.Details)
		}
	}
}
func (f fixture) observedDeploy(object string, c ruleObservation) mdapi.DeployResult {
	p := mdapi.Package{Types: []mdapi.PackageType{member("ValidationRule", object+".P62_Bad")}, Version: "65.0"}
	n, err := mdapi.ParseTree(c.ID, []byte(c.Request.Body))
	if err != nil {
		f.t.Fatal(err)
	}
	n.Name = "validationRules"
	parent := node("CustomObject")
	parent.Children = append(parent.Children, n)
	return f.files(map[string]string{"package.xml": string(p.Marshal()), "objects/" + object + ".object": string(parent.Marshal())})
}
func TestDeploySyntaxErrorObserved(t *testing.T) {
	f := setup(t)
	for _, c := range ruleObservations(t) {
		if c.Request.Path != "ValidationRule" || len(c.Body.ComponentFailures) == 0 {
			continue
		}
		t.Run(c.ID, func(t *testing.T) {
			object := "Contact"
			// Contact lacks the observed LeadSource picklist in the local catalog.
			if c.ID == "deploy-picklist-bare" {
				object = "Lead"
			}
			r := f.observedDeploy(object, c)
			want := c.Body.ComponentFailures[0]
			want.FullName = strings.Replace(want.FullName, "Contact.", object+".", 1)
			if r.Success || len(r.Details.ComponentFailures) != 1 {
				t.Fatal(r.Details)
			}
			got := r.Details.ComponentFailures[0]
			if got.FullName != want.FullName || got.ProblemType != want.ProblemType || got.Problem != want.Problem || f.count(ruleCount) != 0 {
				t.Fatal(got, want)
			}
		})
	}
}
func TestDeployUnsupportedStored(t *testing.T) {
	f := setup(t)
	for _, c := range ruleObservations(t) {
		if c.ID == "deploy-global-user" {
			// $User is live since Plan 64; $Setup stays stored with an Info problem.
			if !strings.Contains(c.Request.Body, "$User.Username") {
				t.Fatal("observation no longer reads $User.Username")
			}
			c.Request.Body = strings.Replace(c.Request.Body, "$User.Username", "$Setup.Cfg__c.Name__c", 1)
			r := f.observedDeploy("Contact", c)
			if !r.Success || r.Details.ComponentSuccesses[0].ProblemType != "Info" || r.Details.ComponentSuccesses[0].Problem != "Global $Setup is not supported yet" || f.count(ruleCount) != 1 {
				t.Fatal(r.Details)
			}
			return
		}
	}
	t.Fatal("missing observation")
}
func TestDeployGlobalUserLive(t *testing.T) {
	f := setup(t)
	for _, c := range ruleObservations(t) {
		if c.ID == "deploy-global-user" {
			r := f.observedDeploy("Contact", c)
			if !r.Success || r.Details.ComponentSuccesses[0].FullName != "Contact.P62_Bad" || r.Details.ComponentSuccesses[0].ProblemType != "" || r.Details.ComponentSuccesses[0].Problem != "" || f.count(ruleCount) != 1 {
				t.Fatal(r.Details)
			}
			return
		}
	}
	t.Fatal("missing observation")
}
func TestRetrieveReturnsPageRules(t *testing.T) {
	f := setup(t)
	for _, c := range ruleObservations(t) {
		if c.ID != "retrieve-order" {
			continue
		}
		err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
			s, err := metadata.LoadSnapshot(f.ctx, tx, f.tenant)
			if err != nil {
				return err
			}
			for _, r := range c.Rules {
				r.Object = "Contact"
				if _, err := validation.Save(f.ctx, tx, &s, f.tenant, "fixture", r); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"CustomObject", "ValidationRule"} {
			name := "Contact"
			names := c.Body.ValidationRules
			if kind == "ValidationRule" {
				name += ".Mid_Order"
				names = []string{"Mid_Order"}
			}
			a, _ := f.retrieve(member(kind, name))
			n, err := mdapi.ParseTree(name, a.Files["objects/Contact.object"])
			if err != nil {
				t.Fatal(err)
			}
			rules := named(n, "validationRules")
			if len(rules) != len(names) {
				t.Fatal(kind, len(rules), names)
			}
			for i, r := range rules {
				if r.Value("fullName") != names[i] {
					t.Fatal(r)
				}
				if names[i] == "Mid_Order" {
					want, err := mdapi.ParseTree(name, []byte(c.Body.MidOrderXML))
					if err != nil || string(want.Marshal()) != string(r.Marshal()) {
						t.Fatal(err, string(r.Marshal()))
					}
				}
			}
		}
		return
	}
	t.Fatal("missing observation")
}

func TestRetrieveRuleIgnoresMigratedRemainder(t *testing.T) {
	f := setup(t)
	f.deployRule("Live")
	// Before migration the parent remainder also contained the child XML.
	_, err := f.Pool.Exec(f.ctx, "update sc_setup.metadata_remainders set xml=$2 where tenant_id=$1 and type='CustomObject' and full_name='Contact'", f.tenant, "<CustomObject>"+embeddedRule("Deleted")+"</CustomObject>")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := f.retrieve(member("CustomObject", "Contact"))
	n, err := mdapi.ParseTree("Contact", a.Files["objects/Contact.object"])
	if err != nil {
		t.Fatal(err)
	}
	rules := named(n, "validationRules")
	if len(rules) != 1 || rules[0].Value("fullName") != "Live" {
		t.Fatal(rules)
	}
}

func TestValidationRuleMemberFromObjectFile(t *testing.T) {
	f := setup(t)
	p := mdapi.Package{Types: []mdapi.PackageType{member("ValidationRule", "Contact.First")}}
	r := f.files(map[string]string{"objects/Contact.object": "<CustomObject>" + embeddedRule("First") + embeddedRule("Second") + "</CustomObject>", "package.xml": string(p.Marshal())})
	if !r.Success || f.count(ruleCount) != 1 {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	props, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "ValidationRule"}})
	if err != nil || len(props) != 1 {
		t.Fatal(props, err)
	}
	v := props[0]
	if v.FullName != "Contact.First" || v.Type != "ValidationRule" || v.FileName != "objects/Contact.object" || v.LastModifiedByID != "fixture" || v.LastModifiedDate == "" {
		t.Fatal(v)
	}
}

func TestDeployRuleLimitsPerComponent(t *testing.T) {
	good := embeddedRule("Good")
	for _, tc := range []struct{ from, to string }{
		{"Good", "Bad Name"}, {"New</errorMessage>", "</errorMessage>"}, {"New</errorMessage>", strings.Repeat("x", 256) + "</errorMessage>"},
		{"<errorMessage>New</errorMessage>", ""}, {"<active>true</active>", ""}, {"<active>", "<description>" + strings.Repeat("x", 1001) + "</description><active>"}, {"ISNEW()", strings.Repeat("x", 3901)},
	} {
		f := setup(t)
		bad := strings.Replace(strings.Replace(good, tc.from, tc.to, 1), ">Good<", ">Invalid<", 1)
		r := f.deploy(archive(t, map[string]string{"objects/Contact.object": "<CustomObject>" + bad + good + "</CustomObject>"}), mdapi.DeployOptions{})
		if r.Status != "SucceededPartial" || len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].ComponentType != "ValidationRule" || r.Details.ComponentFailures[0].ProblemType != "Error" || f.count(ruleCount) != 1 || f.count(ruleCount+" and name='Good'") != 1 {
			t.Fatal(r.ErrorMessage, r.Details)
		}
	}
}

func TestDeployRuleObservationOutcomes(t *testing.T) {

	for _, tc := range []struct {
		id, obj   string
		wantCount int
	}{{"deploy-isnew-in-rule", "Contact", 1}, {"deploy-priorvalue-picklist-bare", "Lead", 0}} {
		t.Run(tc.id, func(t *testing.T) {
			f := setup(t)
			for _, c := range ruleObservations(t) {
				if c.ID == tc.id {
					r := f.observedDeploy(tc.obj, c)
					// D62-06/G62-08: the engine rejects a bare prior picklist comparison that Salesforce accepts.
					if r.Success != (tc.wantCount == 1) || (tc.wantCount == 0 && (len(r.Details.ComponentFailures) != 1 || !strings.Contains(r.Details.ComponentFailures[0].Problem, "picklist"))) || f.count(ruleCount) != tc.wantCount {
						t.Fatal(r.ErrorMessage, r.Details)
					}
					return
				}
			}
			t.Fatal("missing observation")
		})
	}
}

func TestStoredCaseValidationRule(t *testing.T) {
	for _, whole := range []bool{false, true} {
		f := setup(t)
		files := map[string]string{"objects/Case.object": "<CustomObject>" + embeddedRule("Stored") + embeddedRule("Sibling") + "</CustomObject>"}
		if !whole {
			p := mdapi.Package{Types: []mdapi.PackageType{member("ValidationRule", "Case.Stored")}}
			files["package.xml"] = string(p.Marshal())
		}
		r := f.files(files)
		if !r.Success || f.count(ruleCount) != 0 {
			t.Fatal(r.ErrorMessage, r.Details)
		}
		props, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "ValidationRule"}})
		want := 1
		if whole {
			want = 2
		}
		if err != nil || len(props) != want {
			t.Fatal(props, err)
		}
		a, _ := f.retrieve(member("ValidationRule", "Case.Stored"))
		if body := string(a.Files["objects/Case.object"]); !strings.Contains(body, "<fullName>Stored</fullName>") || strings.Contains(body, "<fullName>Sibling</fullName>") {
			t.Fatal(body)
		}
		r = f.destroy("ValidationRule", "Case.Stored")
		if !r.Success || !r.Details.ComponentSuccesses[0].Deleted {
			t.Fatal(r.Details)
		}
		a, _ = f.retrieve(member("CustomObject", "Case"))
		body := string(a.Files["objects/Case.object"])
		if strings.Contains(body, "<fullName>Stored</fullName>") || strings.Contains(body, "<fullName>Sibling</fullName>") != whole {
			t.Fatal(body)
		}
		props, err = ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "ValidationRule"}})
		if err != nil || len(props) != want-1 {
			t.Fatal(props, err)
		}
	}
}

func TestPostDestructiveRemovesNewRule(t *testing.T) {
	for _, object := range []string{"Contact", "Case"} {
		t.Run(object, func(t *testing.T) {
			f := setup(t)
			manifest := mdapi.Package{Types: []mdapi.PackageType{member("ValidationRule", object+".Transient")}}
			r := f.files(map[string]string{"objects/" + object + ".object": "<CustomObject>" + embeddedRule("Transient") + "</CustomObject>", "destructiveChangesPost.xml": string(manifest.Marshal())})
			props, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "ValidationRule"}})
			if !r.Success || err != nil || len(props) != 0 {
				t.Fatal(r.Details, props, err)
			}
		})
	}
}
func TestDeploySetupObjectRuleStoredWithInfo(t *testing.T) {
	f := setup(t)
	r := f.files(map[string]string{"objects/User.object": "<CustomObject>" + embeddedRule("NoTitle") + "</CustomObject>"})
	if !r.Success || len(r.Details.ComponentSuccesses) == 0 || f.count(ruleCount) != 1 {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	for _, m := range r.Details.ComponentSuccesses {
		if m.FullName == "User.NoTitle" {
			if m.ProblemType != "Info" || m.Problem != "Validation rules on setup objects aren't enforced yet." {
				t.Fatal(m)
			}
			return
		}
	}
	t.Fatal("no rule message", r.Details.ComponentSuccesses)
}
