package metadeploy

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// rdRetrieve retrieves the CustomField object.field and returns its node
// and the whole object file.
func (f fixture) rdRetrieve(object, field string) (*mdapi.Node, string) {
	f.t.Helper()
	a, _ := f.retrieve(member("CustomField", object+"."+field))
	raw := a.Files["objects/"+object+".object"]
	root, err := mdapi.ParseTree(object, raw)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, c := range root.Children {
		if c.Name == "fields" && c.Value("fullName") == field {
			return c, string(raw)
		}
	}
	f.t.Fatalf("no field %s in %s", field, raw)
	return nil, ""
}

// rdFilters lists the summaryFilterItems children of n.
func rdFilters(n *mdapi.Node) []*mdapi.Node {
	var out []*mdapi.Node
	for _, c := range n.Children {
		if c.Name == "summaryFilterItems" {
			out = append(out, c)
		}
	}
	return out
}

func TestRollupRetrieveRoundTrip(t *testing.T) {
	f := rdFixture(t)
	// Bare references and an upper-case operation, as deploy accepts them.
	f.rdDeploy("Master__c", rdObject(rdTotal("SUM", rdSum("Amount__c"), rdFilter("Kind__c", "equals", "A"))))
	n, raw := f.rdRetrieve("Master__c", "Total__c")
	if n.Value("type") != "Summary" || n.Value("summaryOperation") != "sum" || n.Value("summaryForeignKey") != "Detail__c.Master__c" ||
		n.Value("summarizedField") != "Detail__c.Amount__c" || n.Value("label") != "Total" {
		t.Fatal(raw)
	}
	if items := rdFilters(n); len(items) != 1 || items[0].Value("field") != "Detail__c.Kind__c" || items[0].Value("operation") != "equals" || items[0].Value("value") != "A" {
		t.Fatal(raw)
	}
	// The retrieved file deploys again without a change or a job.
	r := f.rdDeploy("Master__c", raw)
	if m := rdMessage(t, r, "Master__c.Total__c"); m.Changed || m.Created || !m.Success {
		t.Fatalf("%+v", m)
	}
	if n := f.rdJobs("Master__c", "Total__c"); n != 1 {
		t.Fatal("jobs", n)
	}

	// A stale remainder brings no old filter item, valueField or operation
	// back; its other members stay.
	stale := rdSummary("Total__c", "Total", rdEl("summaryForeignKey", "Detail__c.Master__c"), rdEl("summaryOperation", "MAX"), rdSum("Detail__c.Kind__c"),
		"<summaryFilterItems><field>Detail__c.Due__c</field><operation>equals</operation><valueField>Detail__c.Due__c</valueField></summaryFilterItems>",
		rdFilter("Detail__c.Amount__c", "greaterThan", "5"), rdFilter("Detail__c.Kind__c", "equals", "B"), rdEl("description", "Kept"))
	err := f.scoped(f.ctx, f.tenant, func(tx pgx.Tx) error {
		tag, err := tx.Exec(f.ctx, "UPDATE sc_setup.metadata_remainders SET xml=$3 WHERE tenant_id=$1 AND type='CustomField' AND full_name=$2", f.tenant, "Master__c.Total__c", stale)
		if err == nil && tag.RowsAffected() != 1 {
			t.Errorf("updated %d remainders", tag.RowsAffected())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	n, raw = f.rdRetrieve("Master__c", "Total__c")
	if n.Value("type") != "Summary" || n.Value("summaryOperation") != "sum" || n.Value("summarizedField") != "Detail__c.Amount__c" || n.Value("description") != "Kept" {
		t.Fatal(raw)
	}
	items := rdFilters(n)
	if len(items) != 1 || items[0].Value("field") != "Detail__c.Kind__c" || items[0].Value("value") != "A" || items[0].Child("valueField") != nil {
		t.Fatal(raw)
	}

	// A roll-up made without a deploy has no remainder and still retrieves
	// as a Summary field; a count has no summarized field.
	f.rdCreate(metadata.FieldInput{Object: "Master__c", Name: "Cli__c", Label: "Cli", Type: "RollupSummary",
		Summary: &metadata.Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}})
	if _, ok := f.remainder("CustomField", "Master__c.Cli__c"); ok {
		t.Fatal("Cli__c has a remainder")
	}
	n, raw = f.rdRetrieve("Master__c", "Cli__c")
	if n.Value("type") != "Summary" || n.Value("summaryOperation") != "count" || n.Value("summaryForeignKey") != "Detail__c.Master__c" ||
		n.Child("summarizedField") != nil || n.Value("label") != "Cli" || len(rdFilters(n)) != 0 || strings.Contains(raw, "<type>Number</type>") {
		t.Fatal(raw)
	}
}
