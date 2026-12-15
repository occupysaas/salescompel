package metadeploy

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// rollupGuardFixture adds Master__c, Detail__c with its master-detail
// Master__c, and the count roll-up Master__c.Count__c over Detail__c.
func rollupGuardFixture(t *testing.T) fixture {
	f := setup(t)
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		for _, name := range []string{"Master", "Detail"} {
			if _, err := metadata.CreateObjectTx(f.ctx, tx, f.tenant, metadata.ObjectInput{Name: name + "__c", Label: name, PluralLabel: name + "s"}); err != nil {
				return err
			}
		}
		if _, err := metadata.CreateFieldTx(f.ctx, tx, f.tenant, metadata.FieldInput{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"}); err != nil {
			return err
		}
		if _, err := metadata.CreateFieldTx(f.ctx, tx, f.tenant, metadata.FieldInput{Object: "Master__c", Name: "Count__c", Label: "Count", Type: "RollupSummary",
			Summary: &metadata.Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}}); err != nil {
			return err
		}
		return metadata.BumpRevisionTx(f.ctx, tx, f.tenant)
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// rollupGuardDestroy deploys one post-deploy destructive list of custom
// fields, deleted in the order given.
func (f fixture) rollupGuardDestroy(names ...string) mdapi.DeployResult {
	p := mdapi.Package{Types: []mdapi.PackageType{{Name: "CustomField", Members: names}}}
	return f.files(map[string]string{"destructiveChangesPost.xml": string(p.Marshal())})
}

func (f fixture) rollupGuardGone(names ...string) {
	f.t.Helper()
	s := f.catalog()
	for _, full := range names {
		object, field, _ := strings.Cut(full, ".")
		if _, err := s.Field(object, field); err == nil {
			f.t.Fatalf("%s still exists", full)
		}
	}
}

// TestRollupGuardReferenceDeploy: a deployed master-detail field that would
// let a price book entry delete a roll-up's detail rows fails on its own
// component while the deploy validates, and nothing is created.
func TestRollupGuardReferenceDeploy(t *testing.T) {
	f := rollupGuardFixture(t)
	entry := fieldXML("Entry__c", "MasterDetail", "<referenceTo>PricebookEntry</referenceTo><relationshipName>Entries</relationshipName>")
	r := f.files(map[string]string{"objects/Detail__c.object": "<CustomObject>" + entry + "</CustomObject>"})
	failures := r.Details.ComponentFailures
	if r.Success || len(failures) != 1 || failures[0].FullName != "Detail__c.Entry__c" ||
		!strings.Contains(failures[0].Problem, "would let a price book entry delete the detail rows of roll-up summary field Master__c.Count__c") {
		t.Fatal(r.Status, r.Details)
	}
	if _, err := f.catalog().Field("Detail__c", "Entry__c"); err == nil {
		t.Fatal("Detail__c.Entry__c was created")
	}
}

func TestRollupGuardDestructiveDeploy(t *testing.T) {
	const fk, rollup = "Detail__c.Master__c", "Master__c.Count__c"
	f := rollupGuardFixture(t)

	// The deploy's own check refuses the foreign key while it validates.
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		s, err := metadata.LoadSnapshot(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		for _, c := range []struct {
			c    mdapi.Component
			want string
		}{
			{mdapi.Component{Type: "CustomField", FullName: fk}, "is used by roll-up summary field Master__c.Count__c"},
			{mdapi.Component{Type: "CustomObject", FullName: "Detail__c"}, "is the detail object of roll-up summary field Master__c.Count__c"},
		} {
			messages, step := destructive(f.ctx, &Snapshot{Snapshot: s, Tx: tx}, c.c)
			if step != nil || len(messages) != 1 || messages[0].ProblemType != "Error" || !strings.Contains(messages[0].Problem, c.want) {
				t.Fatalf("%s: step %v, messages %#v", c.c.FullName, step != nil, messages)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// (a) Deleting the foreign key alone fails with the guard's message.
	r := f.rollupGuardDestroy(fk)
	failures := r.Details.ComponentFailures
	if r.Success || len(failures) != 1 || failures[0].FullName != fk || !strings.Contains(failures[0].Problem, "is used by roll-up summary field") {
		t.Fatal(r.Status, r.Details)
	}
	if _, err := f.catalog().Field("Detail__c", "Master__c"); err != nil {
		t.Fatal(err)
	}

	// (b) One list that deletes the roll-up and then its foreign key succeeds.
	if r := f.rollupGuardDestroy(rollup, fk); !r.Success {
		t.Fatal(r.Status, r.Details)
	}
	f.rollupGuardGone(rollup, fk)

	// (c) Two deploys: the roll-up first, then the foreign key.
	g := rollupGuardFixture(t)
	if r := g.rollupGuardDestroy(rollup); !r.Success {
		t.Fatal(r.Status, r.Details)
	}
	g.rollupGuardGone(rollup)
	if r := g.rollupGuardDestroy(fk); !r.Success {
		t.Fatal(r.Status, r.Details)
	}
	g.rollupGuardGone(fk)
}
