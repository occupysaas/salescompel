package metadeploy

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/extsvc"
	"salescompel/internal/openapi"
)

// Plan 105 Task 14: External Service registrations stored before Plan 105
// as metadata components become rows once (D105-13, D105-16).

// convertServices runs the tenant's conversion as import load does.
func (f fixture) convertServices(logs *logLines) error {
	return ConvertTenantExternalServices(f.ctx, f.Pool, f.tenant, logs.logf)
}

// withAPI deploys the External Credential Ext and the Named Credential Api.
func (f fixture) withAPI() {
	f.t.Helper()
	f.Keys = credentialRing(f.t)
	mustSucceed(f.t, f.credentialDeploy(credentialFiles(), rollbackOnError))
}

// blockedSchema is petsSchema with a not keyword, a blocker, and the marker
// as a value next to it.
func blockedSchema(t *testing.T) string {
	return petsWith(t, `"Owner":{"type":"object",`, `"Owner":{"type":"object","example":"`+serviceMarker+`","not":{"type":"string"},`)
}

// serviceConvertState describes the registrations, their operations and the
// stored registrations, without ids or time stamps unless stamps is set
// (then only comparable on one tenant).
func (f fixture) serviceConvertState(stamps bool) string {
	f.t.Helper()
	queries := []string{
		`select coalesce(string_agg(name||':'||label||':'||coalesce(named_credential,'')||':'||revision||':'||source_version||':'||properties||':'||coalesce(created_by,''), ',' order by name),'')
 from sc_setup.external_service_registrations where tenant_id=$1`,
		`select coalesce(string_agg(r.name||'.'||o.name||':'||o.active::text, ',' order by r.name,o.name),'') from sc_setup.external_service_operations o
 join sc_setup.external_service_registrations r on (r.tenant_id,r.id)=(o.tenant_id,o.registration_id) where o.tenant_id=$1`,
		`select coalesce(string_agg(full_name||'/'||sha256, ',' order by full_name),'') from sc_setup.metadata_components where tenant_id=$1 and type='ExternalServiceRegistration'`,
	}
	if stamps {
		queries = append(queries,
			"select coalesce(string_agg(id||'/'||changed_at::text, ',' order by id),'') from sc_setup.external_service_registrations where tenant_id=$1",
			"select coalesce(string_agg(type||'/'||full_name||'/'||modified_at::text, ',' order by type,full_name),'') from sc_setup.metadata_components where tenant_id=$1")
	}
	var out []string
	for _, q := range queries {
		out = append(out, f.scalar(q))
	}
	return strings.Join(out, "\n")
}

// TestConvertExternalServices: a stored 3.0 registration becomes a row and
// its stored row goes, raising the catalog and setup revisions once; a
// blocked one, one the file parser refuses, one whose Named Credential is
// not in the table and one whose name is in the table in another case stay
// as stored and are named in one log line by their codes, never a value; a
// second run changes nothing and bumps nothing.
func TestConvertExternalServices(t *testing.T) {
	f := setup(t)
	f.withAPI()
	f.storedComponent(externalServiceType, "Pets", registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true)))
	f.storedComponent(externalServiceType, "pets", registrationFile("Pets again", "Api", petsSchema))
	f.storedComponent(externalServiceType, "Blocked", registrationFile("Blocked", "Api", blockedSchema(t)))
	f.storedComponent(externalServiceType, "Junk", xmlHead+`<ExternalServiceRegistration xmlns="http://soap.sforce.com/2006/04/metadata"><description>`+
		serviceMarker+`</description></ExternalServiceRegistration>`)
	f.storedComponent(externalServiceType, "NoCred", registrationFile("NoCred", "Nowhere", petsSchema))
	const others = "select coalesce(string_agg(full_name||'/'||sha256||'/'||modified_at::text, ',' order by full_name),'') from sc_setup.metadata_components where tenant_id=$1 and type='ExternalServiceRegistration' and full_name<>'Pets'"
	left := f.scalar(others)
	catalog, setupRev := f.catalogRevision(), f.setupRevision()
	var logs logLines
	if err := f.convertServices(&logs); err != nil {
		t.Fatal(err)
	}
	if f.catalogRevision() != catalog+1 || f.setupRevision() != setupRev+1 {
		t.Fatal("the conversion did not raise the catalog and setup revisions once")
	}
	count := func(t *testing.T, want int, query string, args ...any) {
		t.Helper()
		if n := f.count("select count(*) from sc_setup."+query, args...); n != want {
			t.Errorf("%d, want %d: %s", n, want, query)
		}
	}
	t.Run("row", func(t *testing.T) {
		count(t, 1, "external_service_registrations where tenant_id=$1")
		count(t, 1, `external_service_registrations where tenant_id=$1 and name='Pets' and label='Pets' and named_credential='Api' and status='Complete'
 and provider_type='Custom' and source_version='3.0.3' and source_format='json' and properties=3 and revision=1 and created_by='fixture' and source=convert_to($2,'UTF8')`, petsSchema)
		count(t, 1, "external_service_operations where tenant_id=$1 and name='getPet' and active")
		count(t, 1, "external_service_operations where tenant_id=$1 and name='listOwners' and not active")
	})
	t.Run("stored rows", func(t *testing.T) {
		count(t, 0, "metadata_components where tenant_id=$1 and type='ExternalServiceRegistration' and full_name='Pets'")
		count(t, 4, "metadata_components where tenant_id=$1 and type='ExternalServiceRegistration'")
		if f.scalar(others) != left {
			t.Error("a registration left as stored changed")
		}
	})
	line := ""
	t.Run("log", func(t *testing.T) {
		lines := logs.take()
		if len(lines) != 1 {
			t.Fatalf("%d log lines, want 1", len(lines))
		}
		line = lines[0]
		if strings.Contains(line, serviceMarker) || strings.Contains(line, "Nowhere") {
			t.Fatal("the log line quotes a value of a stored file")
		}
		for _, want := range []string{`ExternalServiceRegistration "Blocked" (not at "/components/schemas/Owner/not"`,
			`ExternalServiceRegistration "Junk" (field label)`, `ExternalServiceRegistration "NoCred" (field namedCredential: not found)`,
			`ExternalServiceRegistration "pets" (a registration of this name is in the table)`} {
			if !strings.Contains(line, want) {
				t.Errorf("the log line lacks %s: %s", want, line)
			}
		}
		if strings.Contains(line, `"Pets"`) {
			t.Errorf("the log line names the converted registration: %s", line)
		}
	})
	t.Run("second run", func(t *testing.T) {
		state, catalog, setupRev := f.serviceConvertState(true), f.catalogRevision(), f.setupRevision()
		if err := f.convertServices(&logs); err != nil {
			t.Fatal(err)
		}
		if f.serviceConvertState(true) != state || f.catalogRevision() != catalog || f.setupRevision() != setupRev {
			t.Fatal("a second run changed rows or bumped a revision")
		}
		if lines := logs.take(); len(lines) != 1 || lines[0] != line {
			t.Errorf("the second run logged %d lines, or another line", len(lines))
		}
	})
}

// TestConvertExternalServicesLimit: at a lowered registration limit, the
// rows in the table and those this run converted count; the registration
// that would pass the limit stays as stored, is logged with the limit, and
// the dry run's check of its file refuses it with the same limit.
func TestConvertExternalServicesLimit(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	files := credentialFiles()
	files[esPath("Pets")] = registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true))
	mustSucceed(t, f.serviceDeploy(files, rollbackOnError))
	limits := extsvc.DefaultLimits()
	limits.Registrations = 2
	lowerServiceLimits(t, limits)
	beta := registrationFile("Beta", "Api", petsSchema)
	f.storedComponent(externalServiceType, "Alpha", registrationFile("Alpha", "Api", petsSchema))
	f.storedComponent(externalServiceType, "Beta", beta)
	catalog, setupRev := f.catalogRevision(), f.setupRevision()
	var logs logLines
	if err := f.convertServices(&logs); err != nil {
		t.Fatal(err)
	}
	if got := f.scalar("select coalesce(string_agg(name, ',' order by name),'') from sc_setup.external_service_registrations where tenant_id=$1"); got != "Alpha,Pets" {
		t.Fatalf("registrations %q, want Alpha,Pets", got)
	}
	if got := f.scalar("select coalesce(string_agg(full_name, ',' order by full_name),'') from sc_setup.metadata_components where tenant_id=$1 and type='ExternalServiceRegistration'"); got != "Beta" {
		t.Fatalf("stored registrations %q, want Beta", got)
	}
	if f.catalogRevision() != catalog+1 || f.setupRevision() != setupRev+1 {
		t.Fatal("the conversion did not raise the catalog and setup revisions once")
	}
	const limit = "the organization would have 3 External Service registrations, more than the limit of 2"
	lines := logs.take()
	if len(lines) != 1 || !strings.Contains(lines[0], `ExternalServiceRegistration "Beta" (limit: `+limit+`)`) || strings.Contains(lines[0], `"Alpha"`) {
		t.Fatalf("log lines %q", lines)
	}
	t.Run("dry run", func(t *testing.T) {
		r := f.check(archive(t, map[string]string{"package.xml": manifestOf(externalServiceType), esPath("Beta"): beta}))
		found := false
		for _, c := range r.Components {
			if c.Component.Type != externalServiceType || c.Component.FullName != "Beta" {
				continue
			}
			found = true
			if c.Outcome != OutcomeFailed || len(c.Messages) == 0 || !strings.Contains(c.Messages[0].Problem, limit) {
				t.Errorf("the check of Beta: outcome %v, messages %+v", c.Outcome, c.Messages)
			}
		}
		if !found {
			t.Error("the check reports no Beta")
		}
	})
	t.Run("second run", func(t *testing.T) {
		state, catalog, setupRev := f.serviceConvertState(true), f.catalogRevision(), f.setupRevision()
		if err := f.convertServices(&logs); err != nil {
			t.Fatal(err)
		}
		if f.serviceConvertState(true) != state || f.catalogRevision() != catalog || f.setupRevision() != setupRev {
			t.Fatal("a second run changed rows or bumped a revision")
		}
	})
}

// TestConvertExternalServicesConcurrent: the worker's conversion and import
// load's converting one tenant at once end as one run does: one row, the
// same stored rows and the same revisions. The second waits on the first's
// lock under the lock_timeout of metadata.OwnerTx; on a slow machine import
// load's may stop there with 55P03 and nothing else (the worker's logs it
// and tries again), and a later run then changes nothing.
func TestConvertExternalServicesConcurrent(t *testing.T) {
	single, double := setup(t), setup(t)
	for _, f := range []fixture{single, double} {
		f.withAPI()
		f.storedComponent(externalServiceType, "Pets", registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true)))
		f.storedComponent(externalServiceType, "Blocked", registrationFile("Blocked", "Api", blockedSchema(t)))
	}
	singleCatalog, singleSetup := single.catalogRevision(), single.setupRevision()
	doubleCatalog, doubleSetup := double.catalogRevision(), double.setupRevision()
	var logs logLines
	if err := single.convertServices(&logs); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	go func() {
		<-start
		errs <- convertStoredServices(double.ctx, double.Pool, []string{double.tenant}, logs.logf)
	}()
	go func() {
		<-start
		errs <- double.convertServices(&logs)
	}()
	close(start)
	for i := 0; i < 2; i++ {
		err := <-errs
		var pg *pgconn.PgError
		if err != nil && !(errors.As(err, &pg) && pg.Code == "55P03") {
			t.Fatal(err)
		}
	}
	if err := double.convertServices(&logs); err != nil {
		t.Fatal(err)
	}
	if n := double.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1"); n != 1 {
		t.Fatalf("%d registrations after two converters, want 1", n)
	}
	if one, two := single.serviceConvertState(false), double.serviceConvertState(false); one != two {
		t.Fatalf("two converters:\n%s\none converter:\n%s", two, one)
	}
	if single.catalogRevision()-singleCatalog != double.catalogRevision()-doubleCatalog || single.setupRevision()-singleSetup != double.setupRevision()-doubleSetup {
		t.Fatal("the revisions moved differently with two converters and with one")
	}
	for _, line := range logs.take() {
		if strings.Contains(line, serviceMarker) {
			t.Fatal("a log line holds the marker")
		}
	}
}

// TestConvertExternalServicesRowError: a registration whose write meets a
// data error (SQLSTATE 23514) is rolled back and stays as stored, named by
// the SQLSTATE, and the rest of the tenant converts; an error not about the
// row (XX000) fails the tenant's run, which writes and logs nothing; a later
// run without the failure converts it.
func TestConvertExternalServicesRowError(t *testing.T) {
	f := setup(t)
	f.withAPI()
	f.storedComponent(externalServiceType, "Boom", registrationFile("Boom", "Api", petsSchema))
	f.storedComponent(externalServiceType, "Pets", registrationFile("Pets", "Api", petsSchema))
	const table = "sc_setup.external_service_registrations"
	drop := f.failWrites("es", table, "INSERT", "name", "Boom", "23514")
	var logs logLines
	if err := f.convertServices(&logs); err != nil {
		t.Fatal(err)
	}
	if got := f.scalar("select coalesce(string_agg(name, ','),'') from sc_setup.external_service_registrations where tenant_id=$1"); got != "Pets" {
		t.Fatalf("registrations %q, want Pets", got)
	}
	if lines := logs.take(); len(lines) != 1 || !strings.Contains(lines[0], `ExternalServiceRegistration "Boom" (SQLSTATE 23514)`) {
		t.Fatalf("log lines %q", lines)
	}
	drop()
	drop = f.failWrites("ex", table, "INSERT", "name", "Boom", "XX000")
	state, catalog := f.serviceConvertState(true), f.catalogRevision()
	if err := f.convertServices(&logs); err == nil {
		t.Fatal("the run succeeded despite the failure")
	}
	if f.serviceConvertState(true) != state || f.catalogRevision() != catalog {
		t.Fatal("a failed run changed rows or the catalog revision")
	}
	if lines := logs.take(); len(lines) != 0 {
		t.Errorf("%d log lines after a failed run", len(lines))
	}
	drop()
	if err := f.convertServices(&logs); err != nil {
		t.Fatal(err)
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='ExternalServiceRegistration'"); n != 0 {
		t.Errorf("%d stored registrations after the later run, want 0", n)
	}
	if n := f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1"); n != 2 {
		t.Errorf("%d registrations after the later run, want 2", n)
	}
	if lines := logs.take(); len(lines) != 0 {
		t.Errorf("%d log lines after a full conversion", len(lines))
	}
}

// TestConvertExternalServicesPanic: a stored document that makes the
// converter panic fails only its tenant's run, which writes nothing and is
// logged without the panic's value; the worker's conversion still returns,
// import load's fails, every YAML decode slot is free again, and a later run
// converts it.
func TestConvertExternalServicesPanic(t *testing.T) {
	f := setup(t)
	f.withAPI()
	f.storedComponent(externalServiceType, "Pets", registrationFile("Pets", "Api", petsSchema))
	slots := freeSlots()
	convertServiceFn = func(*extsvc.Metadata, *openapi.Slot) (*serviceSchema, *serviceFault) { panic(serviceMarker) }
	t.Cleanup(func() { convertServiceFn = convertService })
	state, catalog := f.serviceConvertState(true), f.catalogRevision()
	var logs logLines
	if err := convertStoredServices(f.ctx, f.Pool, []string{f.tenant}, logs.logf); err != nil {
		t.Fatalf("the worker's conversion: %v", err)
	}
	if err := f.convertServices(&logs); !errors.Is(err, errServicePanic) {
		t.Fatalf("import load's conversion: %v, want the panic's error", err)
	}
	if f.serviceConvertState(true) != state || f.catalogRevision() != catalog {
		t.Fatal("a run that panicked changed rows or the catalog revision")
	}
	if n := freeSlots(); n != slots {
		t.Fatalf("%d YAML decode slots free after the runs that panicked, want %d", n, slots)
	}
	lines := logs.take()
	if len(lines) != 1 || !strings.Contains(lines[0], errServicePanic.Error()) || strings.Contains(lines[0], serviceMarker) {
		t.Fatalf("log lines %q", lines)
	}
	convertServiceFn = convertService
	if err := f.convertServices(&logs); err != nil {
		t.Fatal(err)
	}
	if n := f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1"); n != 1 {
		t.Fatalf("%d registrations after the later run, want 1", n)
	}
}

// TestExternalServiceLogCodeQuoted: a pointer in a log code is quoted, so a
// document key with a line break can't split the log line.
func TestExternalServiceLogCodeQuoted(t *testing.T) {
	t.Parallel()
	if got, want := codeAt("not", "/components/schemas/A\nB/not"), `not at "/components/schemas/A\nB/not"`; got != want {
		t.Errorf("codeAt = %s, want %s", got, want)
	}
	if got, want := codeAt("not", "/components/schemas/A\nB"), "not at \"/components/schemas/A\\nB\""; got != want {
		t.Errorf("codeAt = %s, want %s", got, want)
	}
	if got := codeAt("syntax", ""); got != "syntax at the document root" {
		t.Errorf("codeAt at the root = %s", got)
	}
}
