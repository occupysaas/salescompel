package metadeploy

import (
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
	"testing"
)

func guardFixture(t *testing.T) fixture {
	f := setup(t)
	_, err := metadata.CreateField(f.ctx, f.Pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "Num__c", Label: "Num", Type: "Number", Precision: 12, Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	err = metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		s, err := metadata.Load(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		problems, err := validation.Save(f.ctx, tx, &s, f.tenant, "fixture", validation.Rule{Object: "Account", Name: "Limit", Formula: "Num__c > 0", Message: "positive", Active: true})
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func (f fixture) assertGuardFailure(r mdapi.DeployResult, want string) {
	f.t.Helper()
	failures := r.Details.ComponentFailures
	if r.Success || len(failures) != 1 || failures[0].FullName != "Account.Num__c" || failures[0].ProblemType != "Error" || failures[0].Problem != want {
		f.t.Fatal(r.Status, r.Details)
	}
	field, err := f.catalog().Field("Account", "Num__c")
	if err != nil || string(field.Kind()) != "Number" || field.Scale != 2 {
		f.t.Fatal(field, err)
	}
	if err = metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		r, err := validation.Get(f.ctx, tx, f.tenant, "Account.Limit")
		if err == nil && (!r.Active || r.Formula != "Num__c > 0") {
			f.t.Fatal(r)
		}
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
}
func TestDeployDeleteReferencedFieldRefused(t *testing.T) {
	f := guardFixture(t)
	f.assertGuardFailure(f.destroy("CustomField", "Account.Num__c"), "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - Limit.")
}
func TestTypeChangeBreakingRuleRefused(t *testing.T) {
	f := guardFixture(t)
	f.assertGuardFailure(f.files(map[string]string{"objects/Account.object": "<CustomObject>" + fieldXML("Num__c", "Text", "<length>40</length>") + "</CustomObject>"}), "SalesCompel cannot change type on an existing field yet")
}
func TestTypeChangeKeepingRuleAllowed(t *testing.T) {
	// Salesforce accepts this scale change. SalesCompel currently refuses all scale changes.
	f := guardFixture(t)
	f.assertGuardFailure(f.files(map[string]string{"objects/Account.object": "<CustomObject>" + fieldXML("Num__c", "Number", "<precision>12</precision><scale>3</scale>") + "</CustomObject>"}), "SalesCompel cannot change scale on an existing field yet")
}

func projectLookupFixture(t *testing.T) fixture {
	f := setup(t)
	const object = "Project__c"
	if _, err := metadata.CreateObject(f.ctx, f.Pool, f.tenant, metadata.ObjectInput{Name: object, Label: "Project", PluralLabel: "Projects"}); err != nil {
		t.Fatal(err)
	}
	if _, err := metadata.CreateField(f.ctx, f.Pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "Project__c", Label: "Project", Type: "Lookup", ReferenceTo: object}); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestDeployDeleteObjectRuleDependencies(t *testing.T) {
	f := projectLookupFixture(t)
	const object = "Project__c"
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		s, err := metadata.Load(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		for _, r := range []validation.Rule{{Object: object, Name: "Local", Formula: "ISNEW()", Message: "new"}, {Object: "Account", Name: "Remote", Formula: "Project__r.Name = 'x'", Message: "x"}} {
			problems, err := validation.Save(f.ctx, tx, &s, f.tenant, "fixture", r)
			if err != nil {
				return err
			}
			if len(problems) > 0 {
				t.Fatal(problems)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r := f.destroy("CustomObject", object)
	failures := r.Details.ComponentFailures
	if r.Success || len(failures) != 1 || failures[0].FullName != object || failures[0].ProblemType != "Error" || failures[0].Problem != "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - Remote." {
		t.Fatal(r.Status, r.Details)
	}
	if err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		if _, err := validation.Get(f.ctx, tx, f.tenant, "Project__c.Local"); err != nil {
			return err
		}
		return validation.Delete(f.ctx, tx, f.tenant, "Account.Remote")
	}); err != nil {
		t.Fatal(err)
	}
	if r := f.destroy("CustomField", "Account.Project__c"); !r.Success {
		t.Fatal(r)
	}
	if r := f.destroy("CustomObject", object); !r.Success {
		t.Fatal(r)
	}
	if err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		rules, err := validation.List(f.ctx, tx, f.tenant, object)
		if len(rules) > 0 {
			t.Fatal(rules)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteUnreferencedFieldAllowed(t *testing.T) {
	f := guardFixture(t)
	_, err := metadata.CreateField(f.ctx, f.Pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "Other__c", Label: "Other", Type: "Text", Length: 40})
	if err != nil {
		t.Fatal(err)
	}
	if r := f.destroy("CustomField", "Account.Other__c"); !r.Success {
		t.Fatal(r)
	}
	snap := f.catalog()
	if _, err := snap.Field("Account", "Other__c"); err == nil {
		t.Fatal("field still exists")
	}
}

func TestDeployDeleteUncompiledRuleLookup(t *testing.T) {
	f := projectLookupFixture(t)
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		s, err := metadata.Load(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		problems, err := validation.Save(f.ctx, tx, &s, f.tenant, "fixture", validation.Rule{Object: "Account", Name: "Broken", Formula: "Bogus(Project__r.Name)", Message: "broken"})
		if len(problems) == 0 {
			t.Fatal("expected compilation problem")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r := f.destroy("CustomField", "Account.Project__c")
	failures := r.Details.ComponentFailures
	if r.Success || len(failures) != 1 || failures[0].FullName != "Account.Project__c" || failures[0].Problem != "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - Broken." {
		t.Fatal(r)
	}
	if _, err := f.catalog().Field("Account", "Project__c"); err != nil {
		t.Fatal(err)
	}
}

func TestDeployDeleteFieldRuleSavedAfterPreflight(t *testing.T) {
	f := projectLookupFixture(t)
	c := mdapi.Component{Type: "CustomField", FullName: "Account.Project__c"}
	var step *Step
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		s, err := metadata.LoadSnapshot(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		var messages []mdapi.DeployMessage
		messages, step = destructive(f.ctx, &Snapshot{Snapshot: s, Tx: tx}, c)
		if step == nil || len(messages) > 0 {
			t.Fatal(messages)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		s, err := metadata.Load(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		problems, err := validation.Save(f.ctx, tx, &s, f.tenant, "fixture", validation.Rule{Object: "Account", Name: "Late", Formula: "Project__r.Name = 'x'", Message: "x"})
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r := mdapi.DeployResult{Details: details(), NumberComponentErrors: new(int)}
	r.Details.ComponentSuccesses = append(r.Details.ComponentSuccesses, message(c))
	err = f.apply(f.ctx, job{tenant: f.tenant}, []operation{{c: c, step: step, deletion: true}}, &r)
	failures := r.Details.ComponentFailures
	if err == nil || *r.NumberComponentErrors != 1 || len(failures) != 1 || failures[0].FullName != c.FullName || failures[0].ProblemType != "Error" || failures[0].Problem != "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - Late." {
		t.Fatal(err, r.Details)
	}
	if _, err := f.catalog().Field("Account", "Project__c"); err != nil {
		t.Fatal(err)
	}
}
