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
	for range 2 {
		r := f.destroy("ValidationRule", "Contact.First")
		if !r.Success || f.count(ruleCount) != 0 {
			t.Fatal(r.Details)
		}
	}
}
func (f fixture) observedDeploy(object string, c ruleObservation) mdapi.DeployResult {
	p := mdapi.Package{Types: []mdapi.PackageType{member("ValidationRule", object+".P62_Bad")}, Version: "65.0"}
	return f.files(map[string]string{"package.xml": string(p.Marshal()), "objects/" + object + "/validationRules/P62_Bad.validationRule-meta.xml": c.Request.Body})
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
			r := f.observedDeploy("Contact", c)
			if !r.Success || r.Details.ComponentSuccesses[0].ProblemType != "Info" || r.Details.ComponentSuccesses[0].Problem != "Global references are not supported yet" || f.count(ruleCount) != 1 {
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
