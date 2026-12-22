package load

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func personLoad(t *testing.T, files map[string]string) (*testTenant, *Loader) {
	tt := newTestTenant(t)
	if _, err := metadata.CreateField(tt.ctx, tt.pool, tt.tenant, metadata.FieldInput{Object: "Contact", Name: "Flag__c", Label: "Flag", Type: "Checkbox"}); err != nil {
		t.Fatal(err)
	}
	tt.inTx(func(tx pgx.Tx) {
		if _, err := metadata.AddRecordTypeFieldTx(tt.ctx, tx, tt.tenant, "Account"); err != nil {
			t.Fatal(err)
		}
	})
	if err := metadata.EnablePersonAccounts(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	in, _ := writeCSVs(t, files)
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if err := l.loadReferences(tt.ctx); err != nil {
		t.Fatal(err)
	}
	return tt, l
}

const personAccountsCSV = "Id,Name,IsPersonAccount,LastName,PersonEmail,PersonContactId\n001000000000Ac1,Generated,true,One,a@example.org,003000000000Co1\n"
const personContactsCSV = "Id,AccountId,IsPersonAccount,LastName,Email\n003000000000Co1,001000000000Ac1,true,One,"

func TestLoadPersonAccounts(t *testing.T) {
	tt, l := personLoad(t, map[string]string{
		"Account.csv":              personAccountsCSV + "001000000000Ac2,Generated,true,Two,b@example.org,003000000000Co2\n",
		"Contact.csv":              personContactsCSV + "a@example.org\n003000000000Co2,001000000000Ac2,true,Two,b@example.org\n",
		"Task.csv":                 "Id,Subject,WhoId,Status,Priority\n00T000000000001,Call,003000000000Co1,Not Started,Normal\n",
		"Campaign.csv":             "Id,Name\n701000000000001,Campaign\n",
		"CampaignMemberStatus.csv": "Id,CampaignId,Label,HasResponded,IsDefault\n01Y000000000Dt1,701000000000001,Sent,false,true\n",
		"CampaignMember.csv":       "Id,CampaignId,ContactId\n00v000000000001,701000000000001,003000000000Co2\n"})
	a := tt.query("SELECT Name,PersonContactId FROM Account WHERE IsPersonAccount=true ORDER BY Name")
	c := tt.query("SELECT Id,IsPersonAccount FROM Contact ORDER BY LastName")
	if len(a) != 2 || len(c) != 2 || tt.stepCounts(l, "Contact").Skipped["person-contact-merged"] != 2 || tt.stepCounts(l, "Contact").Warnings["person-contact-differs"] != 0 {
		t.Fatalf("%v %v %+v %+v", a, c, tt.stepCounts(l, "Account"), tt.stepCounts(l, "Contact"))
	}
	for i, field := range []string{"WhoId", "ContactId"} {
		obj := []string{"Task", "CampaignMember"}[i]
		r := tt.query("SELECT " + field + " FROM " + obj)
		if len(r) != 1 || r[0][field] != c[i]["Id"] || a[i]["PersonContactId"] != c[i]["Id"] || c[i]["IsPersonAccount"] != true {
			t.Fatalf("%v %v %v %+v", a, c, r, tt.stepCounts(l, obj))
		}
	}
}

func TestLoadPersonContactDiffers(t *testing.T) {
	tt, l := personLoad(t, map[string]string{"Account.csv": personAccountsCSV, "Contact.csv": personContactsCSV + "other@example.org\n"})
	r := tt.query("SELECT Email FROM Contact")
	if len(r) != 1 || r[0]["Email"] != "a@example.org" || tt.stepCounts(l, "Contact").Warnings["person-contact-differs"] != 1 {
		t.Fatal(r, tt.stepCounts(l, "Contact"))
	}
}

func TestLoadPersonContactWithoutAccount(t *testing.T) {
	tt, l := personLoad(t, map[string]string{"Contact.csv": personContactsCSV + "a@example.org\n"})
	if k, code, f := tt.outcome(l, "Contact", 1); k != "failed" || code != "person-account-missing" || f != "AccountId" || len(tt.query("SELECT Id FROM Contact")) != 0 {
		t.Fatal(k, code, f)
	}
}

func TestLoadPersonContactFields(t *testing.T) {
	tt, l := personLoad(t, map[string]string{"Account.csv": personAccountsCSV, "Contact.csv": "Id,AccountId,IsPersonAccount,LastName,Email,Phone,Description\n003000000000Co1,001000000000Ac1,true,One,other@example.org,555,notes\n"})
	c := tt.stepCounts(l, "Contact")
	var report strings.Builder
	renderWarnings(&report, Report{Objects: []ObjectCounts{objectCounts("records", 1, "Contact", c)}})
	if c.Warnings[codeDiffers] != 1 {
		t.Fatal(c)
	}
	for _, name := range []string{"Email", "Phone", "Description"} {
		if !strings.Contains(report.String(), "Contact."+name) {
			t.Error(report.String())
		}
		if rows := c.FirstRows[codeDiffers+":"+name]; len(rows) != 1 || rows[0] != 1 {
			t.Errorf("%s missing: %+v", name, c)
		}
	}
}

func TestLoadPersonContactDisabled(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{"Contact.csv": personContactsCSV + "a@example.org\n"})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if k, c, _ := tt.outcome(l, "Contact", 1); k != "failed" || c != "FEATURENOTENABLED" {
		t.Fatal(k, c)
	}
}

func TestPlanPersonEdgeDisabled(t *testing.T) {
	cat := snap(obj("Account", ref("Primary__c", false, "Contact")), obj("Contact", ref("AccountId", true, "Account")))
	p, err := BuildPlan(cat, []string{"Account", "Contact"})
	if err != nil || p.Records[0].Object != "Contact" {
		t.Fatal(p, err)
	}
}

func TestLoadPersonDeferredMirror(t *testing.T) {
	tt := newTestTenant(t)
	if _, err := metadata.CreateField(tt.ctx, tt.pool, tt.tenant, metadata.FieldInput{Object: "Contact", Name: "Link__c", Label: "Link", Type: "Lookup", ReferenceTo: "Account", ChildRelationshipName: "Links__r"}); err != nil {
		t.Fatal(err)
	}
	if err := metadata.EnablePersonAccounts(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	in, _ := writeCSVs(t, map[string]string{"Account.csv": "Id,LastName,IsPersonAccount,Link__pc\n001000000000Ac1,One,true,001000000000Ac1\n", "Contact.csv": "Id,AccountId,IsPersonAccount,Link__c\n003000000000Co1,001000000000Ac1,true,001000000000Ac1\n"})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	a, c := tt.stepCounts(l, "Account"), tt.stepCounts(l, "Contact")
	if a.Deferred["Link__pc"] != 1 || c.Skipped[codeMerged] != 1 || c.Warnings[codeDiffers] != 0 {
		t.Fatal(a, c)
	}
}

func TestLoadBusinessAccountFalsePersonCheckbox(t *testing.T) {
	tt, l := personLoad(t, map[string]string{"Account.csv": "Id,Name,IsPersonAccount,Flag__pc\n001000000000Ac1,Co,false,false\n"})
	if len(tt.query("SELECT Id FROM Account WHERE IsPersonAccount=false")) != 1 {
		t.Fatal(tt.stepCounts(l, "Account"))
	}
}
