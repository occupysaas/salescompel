package metadeploy

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/credentials"
	"salescompel/internal/mdapi"
	"salescompel/internal/recordid"
)

// accessExtFile is a NoAuthentication External Credential named Ext with
// principals P0 (sequence 0, naming a permission set that doesn't exist),
// P1 (1, Ops, named in other case), P2 (2) and P3 (3).
func accessExtFile() string {
	p := func(name, seq, set string) string {
		s := "<externalCredentialParameters><parameterName>" + name + "</parameterName><parameterType>NamedPrincipal</parameterType>"
		if set != "" {
			s += "<principal>" + set + "</principal>"
		}
		return s + "<sequenceNumber>" + seq + "</sequenceNumber></externalCredentialParameters>"
	}
	return xmlHead + `<ExternalCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Ext</label><authenticationProtocol>NoAuthentication</authenticationProtocol>` +
		p("P0", "0", "Gone") + p("P1", "1", "ops") + p("P2", "2", "") + p("P3", "3", "") + "</ExternalCredential>"
}

func (f fixture) assign(user, set string) {
	f.t.Helper()
	id, err := recordid.New("0Pa")
	if err != nil {
		f.t.Fatal(err)
	}
	tag, err := f.Pool.Exec(f.ctx, `insert into sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
 select $1,tenant_id,$3,id from sc_setup.permission_sets where tenant_id=$2 and name=$4 and not is_owned_by_profile`, id, f.tenant, user, set)
	if err != nil || tag.RowsAffected() != 1 {
		f.t.Fatal(tag, err)
	}
}

// userPrincipal is the principal of Ext that user may use, or "".
func (f fixture) userPrincipal(user string) string {
	f.t.Helper()
	var name string
	err := f.scoped(f.ctx, f.tenant, func(tx pgx.Tx) error {
		p, found, err := credentials.UserPrincipal(f.ctx, tx, f.tenant, user, "ext")
		if found {
			name = p.Name
		}
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return name
}

// TestPrincipalAccess: Review Focus 9 and D104-08. The principal's
// permission set assigned or not; an access entry on a permission set and
// on the profile; enabled false; a set named by no permission set; the
// lowest sequence first; a principal naming a profile's own set; an
// inactive user; a deleted permission set takes
// its access rows; entries merge by identity on redeploy.
func TestPrincipalAccess(t *testing.T) {
	f := setup(t)
	files := map[string]string{"package.xml": manifestOf("ExternalCredential", "PermissionSet"), extPath: accessExtFile(),
		opsPath: setFile("Ops"), "permissionsets/Grant.permissionset": setFile("Grant", accessEntry("Ext-P2", true)),
		"permissionsets/Spare.permissionset": setFile("Spare", accessEntry("Ext-P3", true))}
	mustSucceed(t, f.deploy(archive(t, files), rollbackOnError))

	plain := f.profileUser("Standard User")
	if got := f.userPrincipal(plain); got != "" {
		t.Fatalf("a user with no grant may use %s", got)
	}
	ops := f.profileUser("Standard User")
	f.assign(ops, "Ops")
	granted := f.profileUser("Standard User")
	f.assign(granted, "Grant")
	both := f.profileUser("Standard User")
	f.assign(both, "Grant")
	f.assign(both, "Ops")
	// The profile's own set, also without the assignment provisioning writes.
	admin := f.addUser("System Administrator")
	err := f.scoped(f.ctx, f.tenant, func(tx pgx.Tx) error {
		var set string
		if err := tx.QueryRow(f.ctx, "select permission_set_id from sc_setup.profiles where tenant_id=$1 and name='System Administrator'", f.tenant).Scan(&set); err != nil {
			return err
		}
		_, err := credentials.SetPrincipalAccess(f.ctx, tx, f.tenant, f.principalID("P3"), set, true)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// P0 names the profile's own set: that grants nothing (only a set that
	// is not owned by a profile does), so admin keeps P3.
	if tag, err := f.Pool.Exec(f.ctx, `update sc_setup.external_credential_principals p set permission_set_name=s.name
 from sc_setup.permission_sets s join sc_setup.profiles r on (r.tenant_id,r.permission_set_id)=(s.tenant_id,s.id)
 where p.tenant_id=$1 and p.id=$2 and s.tenant_id=$1 and r.name='System Administrator'`, f.tenant, f.principalID("P0")); err != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, err)
	}
	for user, want := range map[string]string{ops: "P1", granted: "P2", both: "P1", admin: "P3"} {
		if got := f.userPrincipal(user); got != want {
			t.Errorf("principal %q, want %q", got, want)
		}
	}
	f.deactivate(both)
	if got := f.userPrincipal(both); got != "" {
		t.Errorf("an inactive user may use %s", got)
	}

	// Redeploy Grant with another entry only: P2's row stays (merge by
	// identity); enabled false then removes it.
	files = map[string]string{"package.xml": manifestOf("PermissionSet"), "permissionsets/Grant.permissionset": setFile("Grant", accessEntry("Ext-P3", true))}
	mustSucceed(t, f.deploy(archive(t, files), rollbackOnError))
	if n := f.count(accessOf, "Grant"); n != 2 {
		t.Fatalf("%d access rows on Grant after the merge", n)
	}
	files["permissionsets/Grant.permissionset"] = setFile("Grant", accessEntry("Ext-P2", false))
	mustSucceed(t, f.deploy(archive(t, files), rollbackOnError))
	if got := f.userPrincipal(granted); got != "P3" {
		t.Errorf("after enabled false: principal %q, want P3", got)
	}

	// Retrieve: entries come from the table, in scope with the credential.
	retrieveSet := func(types ...mdapi.PackageType) string {
		a, r := f.retrieve(types...)
		if len(r.Messages) != 0 {
			t.Fatalf("messages %+v", r.Messages)
		}
		return string(a.Files["permissionsets/Grant.permissionset"])
	}
	with := retrieveSet(member("PermissionSet", "Grant"), member("ExternalCredential", "Ext"))
	if !strings.Contains(with, "<externalCredentialPrincipal>Ext-P3</externalCredentialPrincipal>") || strings.Contains(with, "Ext-P2") {
		t.Errorf("with the credential:\n%s", with)
	}
	if without := retrieveSet(member("PermissionSet", "Grant")); strings.Contains(without, accessTag) {
		t.Errorf("without the credential:\n%s", without)
	}
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and strpos(xml,$2)>0", accessTag); n != 0 {
		t.Errorf("%d remainders hold an access entry", n)
	}

	// Deleting a permission set deletes its access rows.
	if n := f.count(accessOf, "Spare"); n != 1 {
		t.Fatalf("%d access rows on Spare", n)
	}
	mustSucceed(t, f.destroy("PermissionSet", "Spare"))
	if n := f.count("select count(*) from sc_setup.external_credential_principal_access where tenant_id=$1 and principal_id=$2", f.principalID("P3")); n != 2 {
		t.Errorf("%d access rows for P3 after the delete, want Grant's and the profile's", n)
	}
}
