package metadeploy

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// TestConvertCredentialsConcurrent (Review Focus 14): two converters on one tenant at
// once, as the worker and import load may run, end as one run does. The
// second waits on the first's lock under the lock_timeout of
// metadata.OwnerTx; on a slow machine it may stop there with 55P03 and
// nothing else, and a later run then changes nothing.
func TestConvertCredentialsConcurrent(t *testing.T) {
	ring := credentialRing(t)
	single, double := setup(t), setup(t)
	single.seedConversion()
	double.seedConversion()
	singleBefore, doubleBefore := single.setupRevision(), double.setupRevision()
	var logs logLines
	if err := single.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			errs <- double.convert(ring, &logs)
		}()
	}
	close(start)
	succeeded := 0
	for i := 0; i < 2; i++ {
		err := <-errs
		var pg *pgconn.PgError
		switch {
		case err == nil:
			succeeded++
		case errors.As(err, &pg) && pg.Code == "55P03":
		default:
			t.Fatal(err)
		}
	}
	if succeeded == 0 {
		t.Fatal("neither converter succeeded")
	}
	if err := double.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	if one, two := single.convertState(false), double.convertState(false); one != two {
		t.Fatalf("two converters:\n%s\none converter:\n%s", two, one)
	}
	if one, two := single.setupRevision()-singleBefore, double.setupRevision()-doubleBefore; one != two {
		t.Fatalf("setup revision moved by %d with two converters, %d with one", two, one)
	}
}

// TestConvertOneTenant: converting one tenant leaves another tenant's
// stored rows and tables as they are.
func TestConvertOneTenant(t *testing.T) {
	ring := credentialRing(t)
	a, b := setup(t), setup(t)
	a.storedComponent("NamedCredential", "Leg", legacyFile("Leg", convertMarker))
	b.storedComponent("NamedCredential", "Leg", legacyFile("Leg", convertMarker))
	state, revision := b.convertState(true), b.setupRevision()
	var logs logLines
	if err := a.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	const named = "select count(*) from sc_setup.named_credentials where tenant_id=$1 and name='Leg'"
	const stored = "select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='NamedCredential'"
	if a.count(named) != 1 || a.count(stored) != 0 {
		t.Error("the converted tenant was not converted")
	}
	if b.count(named) != 0 || b.count(stored) != 1 || b.convertState(true) != state || b.setupRevision() != revision {
		t.Error("the other tenant changed")
	}
}

// TestConvertCaseNamesWithoutKey: without a key, two stored rows whose names
// differ only in case fill one table row once; the skipped one, which keeps
// its password, is named in the warning; a second run changes nothing and
// doesn't rename it back.
func TestConvertCaseNamesWithoutKey(t *testing.T) {
	f := setup(t)
	f.storedComponent("NamedCredential", "Leg", legacyFile("Leg", convertMarker))
	f.storedComponent("NamedCredential", "leg", legacyFile("leg", convertMarker))
	var logs logLines
	if err := f.convert(nil, &logs); err != nil {
		t.Fatal(err)
	}
	if n := f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1"); n != 1 {
		t.Fatalf("%d named credentials, want 1", n)
	}
	const skipped = `skipped, same name in another case, its stored password stays until a run with a key drops it: NamedCredential "leg"`
	warned := func(when string) {
		t.Helper()
		lines := logs.take()
		if len(lines) != 1 || strings.Contains(lines[0], convertMarker) {
			t.Fatalf("%s: %d warning lines, or the marker in one", when, len(lines))
		}
		if !strings.Contains(lines[0], skipped) {
			t.Errorf("%s: the warning doesn't name the skipped row: %s", when, lines[0])
		}
	}
	warned("first run")
	state, revision := f.convertState(true), f.setupRevision()
	if err := f.convert(nil, &logs); err != nil {
		t.Fatal(err)
	}
	if f.convertState(true) != state || f.setupRevision() != revision {
		t.Fatal("a second run changed rows or the setup revision")
	}
	warned("second run")
}

// TestConvertAccessDroppedWithStoredExternal (D104-08): an access entry
// whose External Credential is still a stored component (refused here) is
// dropped from the remainder, named and grants nothing; a later deploy of
// that External Credential with that principal, and another run, give the
// permission set no access row.
func TestConvertAccessDroppedWithStoredExternal(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	mustSucceed(t, f.credentialDeploy(map[string]string{opsPath: setFile("Ops")}, rollbackOnError))
	f.storedComponent("ExternalCredential", "X", extFile("Unsupported", "P"))
	f.storedRemainder("PermissionSet", "Ops", setFile("Ops", accessEntry("X-P", true)))
	var logs logLines
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	count := func(want int, query string) {
		t.Helper()
		if n := f.count("select count(*) from sc_setup." + query); n != want {
			t.Errorf("%d, want %d: %s", n, want, query)
		}
	}
	count(1, "metadata_components where tenant_id=$1 and type='ExternalCredential' and full_name='X'")
	count(0, "external_credentials where tenant_id=$1")
	count(0, "metadata_remainders where tenant_id=$1 and strpos(xml,'X-P')>0")
	if n := f.count(accessOf, "Ops"); n != 0 {
		t.Errorf("%d access rows on Ops", n)
	}
	lines := logs.take()
	if len(lines) != 1 {
		t.Fatalf("%d warning lines, want 1", len(lines))
	}
	for _, want := range []string{
		`kept as stored without its secrets, not converted (enter them again): ExternalCredential "X"`,
		`principal access entries dropped: PermissionSet "Ops": "X-P"`,
	} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("the warning lacks %s: %s", want, lines[0])
		}
	}
	mustSucceed(t, f.credentialDeploy(map[string]string{"externalCredentials/X.externalCredential": extFile("NoAuthentication", "P")}, rollbackOnError))
	count(1, "external_credential_principals where tenant_id=$1 and name='P'")
	count(0, "metadata_components where tenant_id=$1 and type='ExternalCredential'")
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	if n := f.count(accessOf, "Ops"); n != 0 {
		t.Errorf("after the deploy of X and another run: %d access rows on Ops", n)
	}
}

// failWrites makes a write of the tenant fail in table on the row whose
// column is value, with SQLSTATE code, through a trigger dropped when the
// test ends or when the returned func is called. tag keeps the trigger's
// name apart from the test's others.
func (f fixture) failWrites(tag, table, events, column, value, code string) (drop func()) {
	f.t.Helper()
	name := pgx.Identifier{"cvfail_" + tag + "_" + f.tenant}.Sanitize()
	fn := pgx.Identifier{"sc_setup", "cvfail_" + tag + "_" + f.tenant}.Sanitize()
	row := "NEW"
	if !strings.Contains(events, "INSERT") {
		row = "OLD"
	}
	for _, sql := range []string{
		"CREATE FUNCTION " + fn + "() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic conversion failure' USING ERRCODE = '" + code + "'; END $$",
		"REVOKE EXECUTE ON FUNCTION " + fn + "() FROM PUBLIC",
		"CREATE TRIGGER " + name + " BEFORE " + events + " ON " + table + " FOR EACH ROW WHEN (" + row + ".tenant_id='" + f.tenant + "' AND " + row + "." + column + "='" + value + "') EXECUTE FUNCTION " + fn + "()",
	} {
		if _, err := f.Pool.Exec(f.ctx, sql); err != nil {
			f.t.Fatal(err)
		}
	}
	drop = func() {
		f.Pool.Exec(f.ctx, "DROP TRIGGER IF EXISTS "+name+" ON "+table)
		f.Pool.Exec(f.ctx, "DROP FUNCTION IF EXISTS "+fn+"()")
	}
	f.t.Cleanup(drop)
	return drop
}

// TestConvertFailureRolledBack: a component whose conversion meets a data
// error (SQLSTATE 23514) is rolled back and kept without its secrets, a
// remainder that meets one is left as it is, both are named, and the rest
// of the tenant converts.
func TestConvertFailureRolledBack(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	f.storedComponent("NamedCredential", "Boom", legacyFile("Boom", convertMarker))
	f.storedComponent("NamedCredential", "Leg", legacyFile("Leg", convertMarker))
	grant := setFile("Grant", accessEntry("Gone-P9", true))
	f.storedRemainder("PermissionSet", "Grant", grant)
	f.failWrites("n", "sc_setup.named_credentials", "INSERT", "name", "Boom", "23514")
	f.failWrites("r", "sc_setup.metadata_remainders", "UPDATE OR DELETE", "full_name", "Grant", "23514")
	var logs logLines
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	count := func(want int, query string, args ...any) {
		t.Helper()
		if n := f.count("select count(*) from sc_setup."+query, args...); n != want {
			t.Errorf("%d, want %d: %s", n, want, query)
		}
	}
	count(1, "named_credentials where tenant_id=$1 and name='Leg'")
	count(0, "named_credentials where tenant_id=$1 and name='Boom'")
	count(1, "credential_secrets where tenant_id=$1")
	count(0, "metadata_remainders where tenant_id=$1 and type='NamedCredential' and full_name='Boom'")
	count(1, `metadata_components where tenant_id=$1 and full_name='Boom' and strpos(convert_from(content,'UTF8'),$2)=0
 and strpos(convert_from(content,'UTF8'),'<password')>0`, convertMarker)
	count(1, "metadata_remainders where tenant_id=$1 and type='PermissionSet' and full_name='Grant' and xml=$2", grant)
	lines := logs.take()
	if len(lines) != 1 || strings.Contains(lines[0], convertMarker) {
		t.Fatalf("%d warning lines, or the marker in one", len(lines))
	}
	for _, want := range []string{`not converted, kept without its secrets (enter them again): NamedCredential "Boom"`, `not converted, left as it is: PermissionSet "Grant"`} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("the warning lacks %s: %s", want, lines[0])
		}
	}
	if strings.Contains(lines[0], "Gone-P9") {
		t.Errorf("the warning names an entry of a remainder rolled back: %s", lines[0])
	}
}

// TestConvertOtherErrorFailsRun: an error that is not about the row (here
// SQLSTATE XX000) fails the tenant's run, which empties nothing: the stored
// row keeps its password and nothing is logged; a later run without the
// failure converts it.
func TestConvertOtherErrorFailsRun(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	f.storedComponent("NamedCredential", "Boom", legacyFile("Boom", convertMarker))
	drop := f.failWrites("x", "sc_setup.named_credentials", "INSERT", "name", "Boom", "XX000")
	var logs logLines
	if err := f.convert(ring, &logs); err == nil {
		t.Fatal("the run succeeded despite the failure")
	}
	const stored = "select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='NamedCredential' and full_name='Boom' and position(convert_to($2,'UTF8') in content)>0"
	if f.count(stored, convertMarker) != 1 {
		t.Error("the stored row with its password: not found")
	}
	if n := f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1"); n != 0 {
		t.Errorf("%d named credentials after a failed run", n)
	}
	if lines := logs.take(); len(lines) != 0 {
		t.Errorf("%d warning lines after a failed run", len(lines))
	}
	drop()
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	if n := f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1 and name='Boom' and kind='Legacy'"); n != 1 {
		t.Errorf("%d named credentials Boom after the later run, want 1", n)
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='NamedCredential'"); n != 0 {
		t.Errorf("%d stored Named Credentials after the later run, want 0", n)
	}
	if f.count(stored, convertMarker) != 0 {
		t.Error("the stored password after the later run: found")
	}
}

// TestConvertDropsUnkeepableRefused: a stored Named Credential refused only
// for a header value whose URL text is not one URL would be accepted with
// that value emptied, and one held back by a missing External Credential
// would convert later with its header URL shortened: both are dropped and
// named, not kept; one held back without such a value is kept; a second run
// changes nothing.
func TestConvertDropsUnkeepableRefused(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	param := func(typ, name, value string) string {
		return `<namedCredentialParameters><parameterName>` + name + `</parameterName><parameterType>` + typ +
			`</parameterType><parameterValue>` + value + `</parameterValue></namedCredentialParameters>`
	}
	file := xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Hdr</label><namedCredentialType>SecuredEndpoint</namedCredentialType>` +
		param("Url", "DefaultEndpoint", "https://api.example.com/v1") +
		`<namedCredentialParameters><parameterName>DefaultAuth</parameterName><parameterType>Authentication</parameterType><externalCredential>Ext</externalCredential></namedCredentialParameters>` +
		param("HttpHeader", "X-A", "https://h.example.com/x {!Bad") + `</NamedCredential>`
	f.storedComponent("NamedCredential", "Hdr", file)
	// Accepted, held back only because External Credential Ext is missing,
	// with a header URL whose query emptying would change: dropped too.
	hook := xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Hook</label><namedCredentialType>SecuredEndpoint</namedCredentialType>` +
		param("Url", "DefaultEndpoint", "https://api.example.com/v1") +
		`<namedCredentialParameters><parameterName>DefaultAuth</parameterName><parameterType>Authentication</parameterType><externalCredential>Ext</externalCredential></namedCredentialParameters>` +
		param("HttpHeader", "X-B", "https://cb.example.com/hook?sig=sigmark") + `</NamedCredential>`
	f.storedComponent("NamedCredential", "Hook", hook)
	// Held back the same way without a URL to change: kept.
	plain := strings.Replace(hook, "https://cb.example.com/hook?sig=sigmark", "fixed", 1)
	plain = strings.Replace(plain, "<label>Hook</label>", "<label>Plain</label>", 1)
	f.storedComponent("NamedCredential", "Plain", plain)
	var logs logLines
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='NamedCredential' and full_name<>'Plain'"); n != 0 {
		t.Errorf("%d stored Named Credentials besides Plain, want 0", n)
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='NamedCredential' and full_name='Plain'"); n != 1 {
		t.Errorf("Plain stored %d times, want 1", n)
	}
	if n := f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1"); n != 0 {
		t.Errorf("%d named credentials, want 0", n)
	}
	lines := logs.take()
	if len(lines) != 1 || !strings.Contains(lines[0], `dropped, emptying its secrets would change what it converts to (deploy it again): NamedCredential "Hdr", NamedCredential "Hook"`) ||
		!strings.Contains(lines[0], `not converted (enter them again): NamedCredential "Plain"`) || strings.Contains(lines[0], "sigmark") {
		t.Errorf("warning lines %d: Hdr and Hook not named as dropped, Plain not as kept, or the marker is in it", len(lines))
	}
	revision := f.setupRevision()
	before := f.convertState(true)
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	if f.convertState(true) != before || f.setupRevision() != revision {
		t.Error("a second run changed the state or the setup revision")
	}
}

// TestConvertFailedRowWithURLDropped: a Named Credential whose conversion
// meets a data error and whose header URL emptying would shorten is
// dropped and named, not kept, so no later run converts it changed.
func TestConvertFailedRowWithURLDropped(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	f.storedComponent("ExternalCredential", "Ext", extFile("NoAuthentication", "P1"))
	file := xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Hook</label><namedCredentialType>SecuredEndpoint</namedCredentialType>` +
		`<namedCredentialParameters><parameterName>DefaultEndpoint</parameterName><parameterType>Url</parameterType><parameterValue>https://api.example.com/v1</parameterValue></namedCredentialParameters>` +
		`<namedCredentialParameters><parameterName>DefaultAuth</parameterName><parameterType>Authentication</parameterType><externalCredential>Ext</externalCredential></namedCredentialParameters>` +
		`<namedCredentialParameters><parameterName>X-B</parameterName><parameterType>HttpHeader</parameterType><parameterValue>https://cb.example.com/hook?sig=` + convertMarker + `</parameterValue></namedCredentialParameters></NamedCredential>`
	f.storedComponent("NamedCredential", "Hook", file)
	f.failWrites("h", "sc_setup.named_credentials", "INSERT", "name", "Hook", "23514")
	var logs logLines
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='NamedCredential'"); n != 0 {
		t.Errorf("%d stored Named Credentials, want 0", n)
	}
	if n := f.count("select count(*) from sc_setup.external_credentials where tenant_id=$1"); n != 1 {
		t.Errorf("%d External Credentials, want 1", n)
	}
	lines := logs.take()
	if len(lines) != 1 || strings.Contains(lines[0], convertMarker) ||
		!strings.Contains(lines[0], `dropped, emptying its secrets would change what it converts to (deploy it again): NamedCredential "Hook"`) {
		t.Errorf("%d warning lines: Hook not named as dropped, or the marker is in it", len(lines))
	}
}

// TestConvertRefusedDropFailsClosed: a refused file that emptying makes
// acceptable (a password element with child elements, refused as "text
// only"; emptied it holds none) is to be dropped; when its delete meets a
// data error the failed path decides the same way, so the delete fails
// again outside the savepoint and the run fails, emptying nothing; it is
// never kept in the acceptable emptied form.
func TestConvertRefusedDropFailsClosed(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	file := xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Pw</label><namedCredentialType>Legacy</namedCredentialType>` +
		`<endpoint>https://legacy.example.com</endpoint><principalType>NamedUser</principalType><protocol>Password</protocol><username>svc</username>` +
		`<password><v>` + convertMarker + `</v></password></NamedCredential>`
	f.storedComponent("NamedCredential", "Pw", file)
	f.failWrites("d", "sc_setup.metadata_components", "DELETE", "full_name", "Pw", "23514")
	var logs logLines
	if err := f.convert(ring, &logs); err == nil {
		t.Fatal("the run succeeded although the drop failed")
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='NamedCredential' and full_name='Pw' and content=$2", []byte(file)); n != 1 {
		t.Error("the stored row changed")
	}
	if n := f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1"); n != 0 {
		t.Errorf("%d named credentials, want 0", n)
	}
}
