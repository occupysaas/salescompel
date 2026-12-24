package platform

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// operatorStore signs in as the documented operator: a login that is a member
// of salescompel_owner and no superuser, so row security applies to it.
func operatorStore(t *testing.T, s *Store) *Store {
	t.Helper()
	ctx := t.Context()
	name := "load_operator_" + rand.Text()
	role := pgx.Identifier{name}.Sanitize()
	if _, err := s.pool.Exec(ctx, "CREATE ROLE "+role+" LOGIN PASSWORD '"+name+"'; GRANT salescompel_owner TO "+role); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := s.pool.Exec(context.Background(), "DROP OWNED BY "+role+"; DROP ROLE "+role); err != nil {
			t.Errorf("drop the test operator: %v", err)
		}
	})
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, name)
	o, err := OpenOperator(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(o.Close)
	return o
}

// The other load tests connect as a superuser, whom row security skips.
func TestLoadMetadataAsOperator(t *testing.T) {
	s := testStore(t)
	setTestBlobStore(t, s)
	o := operatorStore(t, s)
	setTestBlobStore(t, o)
	tenant, _ := rehearsalTenant(t, o)
	export, meta := rehearsalInput(t)
	r, err := o.Load(t.Context(), LoadOptions{Tenant: tenant, Inputs: []string{export}, Metadata: meta, AcceptBlockers: true, Out: filepath.Join(t.TempDir(), "load")})
	if err != nil {
		t.Fatalf("exit %d: %v", r.Exit, err)
	}
	if err := o.DeleteRehearsalTenant(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
}

// One component the deploy refuses must not stop the others.
func TestLoadLeavesOutRefusedMetadata(t *testing.T) {
	s := testStore(t)
	setTestBlobStore(t, s)
	o := operatorStore(t, s)
	setTestBlobStore(t, o)
	ctx := t.Context()
	const ns = ` xmlns="http://soap.sforce.com/2006/04/metadata"`
	meta := writeZip(t, map[string]string{
		"package.xml": `<Package` + ns + `><types><members>*</members><name>CustomObject</name></types><types><members>*</members><name>Profile</name></types>` +
			`<types><members>*</members><name>EmailTemplate</name></types><types><members>site/content</members><name>DigitalExperienceBundle</name></types><version>65.0</version></Package>`,
		// Opportunity is a standard object, so the total is stored, not calculated.
		"objects/Account.object": `<CustomObject` + ns + `><fields><fullName>Total__c</fullName><label>Total</label><type>Summary</type><summarizedField>Opportunity.Amount</summarizedField>` +
			`<summaryForeignKey>Opportunity.AccountId</summaryForeignKey><summaryOperation>sum</summaryOperation></fields></CustomObject>`,
		"profiles/Sellers.profile": `<Profile` + ns + `><custom>true</custom><userLicense>Salesforce</userLicense>` +
			`<fieldPermissions><editable>false</editable><field>Account.Total__c</field><readable>true</readable></fieldPermissions>` +
			`<fieldPermissions><editable>true</editable><field>Account.Industry</field><readable>true</readable></fieldPermissions></Profile>`,
		"email/Gone/Hello.email":               "Hello",
		"email/Gone/Hello.email-meta.xml":      `<EmailTemplate` + ns + `><available>true</available><encodingKey>UTF-8</encodingKey><name>Hello</name><style>none</style><subject>Hi</subject><type>text</type></EmailTemplate>`,
		"digitalExperiences/site/content.json": "{}",
	})
	export := writeZip(t, map[string]string{"Account.csv": "Id,Name\n" + rid("001000000000Lo1") + ",Acme\n"})
	tenant, _ := rehearsalTenant(t, o)
	opts := LoadOptions{Tenant: tenant, Inputs: []string{export}, Metadata: meta, Out: filepath.Join(t.TempDir(), "load")}
	if r, err := o.Load(ctx, opts); r.Exit != 2 {
		t.Fatalf("without --accept-blockers: exit %d %v", r.Exit, err)
	}
	zipped, err := os.ReadFile(meta)
	if err != nil {
		t.Fatal(err)
	}
	var admin string
	if err := s.pool.QueryRow(ctx, "SELECT id FROM public.users WHERE tenant_id=$1", tenant).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if _, err := o.deployMetadata(ctx, tenant, admin, zipped, false); err == nil || !strings.Contains(err.Error(), "email/Gone/Hello.email: Cannot find folder: Gone") {
		t.Fatalf("a strict deploy names what failed: %v", err)
	}
	opts.AcceptBlockers = true
	r, err := o.Load(ctx, opts)
	if err != nil || r.Exit != 0 {
		t.Fatalf("exit %d: %v", r.Exit, err)
	}
	var left []string
	for _, c := range r.Report.MetadataLeftOut {
		left = append(left, c.File)
	}
	slices.Sort(left)
	if want := []string{"digitalExperiences/site/content.json", "email/Gone/Hello.email"}; !slices.Equal(left, want) {
		t.Fatalf("left out %v, want %v", left, want)
	}
	md, err := os.ReadFile(filepath.Join(opts.Out, "load-report.md"))
	if err != nil || !strings.Contains(string(md), "| EmailTemplate | Gone/Hello | Cannot find folder: Gone |") {
		t.Fatalf("report: %v\n%s", err, md)
	}
	var fields string
	if err := s.pool.QueryRow(ctx, `SELECT string_agg(f.field,',' ORDER BY f.field) FROM sc_setup.field_permissions f JOIN sc_setup.profiles p ON (p.tenant_id,p.permission_set_id)=(f.tenant_id,f.parent_id)
		WHERE p.tenant_id=$1 AND p.name='Sellers'`, tenant).Scan(&fields); err != nil || fields != "Account.Industry" {
		t.Fatalf("the profile's fields: %q %v", fields, err)
	}
	if err := o.DeleteRehearsalTenant(ctx, tenant); err != nil {
		t.Fatal(err)
	}
}
