package metadeploy

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/mdapi"
)

// convertMarker stands for a password stored before Plan 104; tests print
// only whether it was found.
const convertMarker = "convert-marker-7Q"

// logLines captures the conversion's log lines.
type logLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *logLines) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logLines) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.lines
	l.lines = nil
	return out
}

// convert runs the tenant's conversion as import load does.
func (f fixture) convert(keys *credkeys.Ring, logs *logLines) error {
	return ConvertTenantCredentials(f.ctx, f.Pool, keys, f.tenant, logs.logf)
}

// badFile is a legacy Named Credential the parser refuses (an oauth field),
// holding the marker as a password, in its URL's user name, query and
// fragment, and in an XML comment.
func badFile() string {
	return xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Bad</label>` +
		`<endpoint>https://svc:` + convertMarker + `@bad.example.com/p?key=` + convertMarker + `#` + convertMarker + `</endpoint>` +
		`<principalType>NamedUser</principalType><protocol>Password</protocol><oauthToken>tok</oauthToken><password>` + convertMarker + `</password>` +
		`<!-- pw=` + convertMarker + ` --></NamedCredential>`
}

// retrieveForm is raw as a retrieve since Plan 104 writes it.
func retrieveForm(t *testing.T, raw string) string {
	t.Helper()
	n, err := mdapi.ParseTree(legPath, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return string(credentials.WithoutSecrets(n).Marshal())
}

func (f fixture) storedRemainder(kind, name, xml string) {
	f.t.Helper()
	if _, err := f.Pool.Exec(f.ctx, "insert into sc_setup.metadata_remainders values($1,$2,$3,$4) on conflict(tenant_id,type,full_name) do update set xml=excluded.xml",
		f.tenant, kind, name, xml); err != nil {
		f.t.Fatal(err)
	}
}

// storedJob writes a finished job holding zip.
func (f fixture) storedJob(id, kind string, zip []byte) {
	f.t.Helper()
	if _, err := f.Pool.Exec(f.ctx, "insert into sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,zip,completed_at) values($2,$1,$3,'fixture','Succeeded',$4,now())",
		f.tenant, id, kind, zip); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) pending(kind, name string) bool {
	f.t.Helper()
	var ok bool
	err := f.scoped(f.ctx, f.tenant, func(tx pgx.Tx) error {
		var err error
		ok, err = credentials.Pending(f.ctx, tx, f.tenant, kind, name)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return ok
}

// noMarkerInZips opens every zip of the tenant's jobs and fails when a file
// in one holds the marker, naming the job and the file only.
func (f fixture) noMarkerInZips(t *testing.T) {
	t.Helper()
	type job struct {
		id  string
		zip []byte
	}
	rows, err := f.Pool.Query(f.ctx, "select id,zip from sc_setup.metadata_jobs where tenant_id=$1 and zip is not null order by id", f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (job, error) {
		var j job
		err := r.Scan(&j.id, &j.zip)
		return j, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) == 0 {
		t.Fatal("no zip to read")
	}
	for _, j := range jobs {
		r, err := zip.NewReader(bytes.NewReader(j.zip), int64(len(j.zip)))
		if err != nil {
			t.Errorf("job %s: the zip can't be opened", j.id)
			continue
		}
		for _, file := range r.File {
			rc, err := file.Open()
			if err != nil {
				t.Errorf("job %s, file %s can't be opened", j.id, file.Name)
				continue
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Errorf("job %s, file %s can't be read", j.id, file.Name)
				continue
			}
			if bytes.Contains(data, []byte(convertMarker)) {
				t.Errorf("job %s, file %s holds the marker", j.id, file.Name)
			}
		}
	}
}

func (f fixture) scalar(query string) string {
	f.t.Helper()
	var out string
	if err := f.Pool.QueryRow(f.ctx, query, f.tenant).Scan(&out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

// seedConversion writes rows as deploys before Plan 104 left them: an
// External Credential, a legacy Named Credential with the marker password,
// a SecuredEndpoint one on it, a refused one holding the marker, one naming
// a missing External Credential, one that can't be read, access entries in
// a permission set and a profile remainder, and finished jobs with zips.
func (f fixture) seedConversion() {
	f.t.Helper()
	mustSucceed(f.t, f.credentialDeploy(map[string]string{opsPath: setFile("Ops")}, rollbackOnError))
	f.storedComponent("ExternalCredential", "Ext", extFile("NoAuthentication", "P1", "P2"))
	f.storedComponent("NamedCredential", "Leg", legacyFile("Leg", convertMarker))
	f.storedComponent("NamedCredential", "Api", apiFile("Ext"))
	f.storedComponent("NamedCredential", "Bad", badFile())
	f.storedComponent("NamedCredential", "Miss", apiFile("Nowhere"))
	f.storedComponent("NamedCredential", "Junk", xmlHead+"<NamedCredential><password>"+convertMarker+"</password>")
	f.storedRemainder("PermissionSet", "Ops", setFile("Ops", accessEntry("Ext-P1", true), accessEntry("Gone-P9", true)))
	f.storedRemainder("Profile", "Admin", profileFile(accessEntry("Ext-P2", true)))
	f.storedJob("09Sconvert0001", "retrieve", archive(f.t, map[string]string{legPath: legacyFile("Leg", convertMarker)}))
	f.storedJob("09Sconvert0002", "retrieve", archive(f.t, map[string]string{opsPath: setFile("Ops")}))
	// Retrieved since Plan 104: a credential file in the form a retrieve
	// writes stays; the same form with a user name in its URL goes.
	f.storedJob("09Sconvert0004", "retrieve", archive(f.t, map[string]string{legPath: retrieveForm(f.t, legacyFile("Leg", convertMarker))}))
	f.storedJob("09Sconvert0005", "retrieve", archive(f.t, map[string]string{legPath: retrieveForm(f.t,
		strings.Replace(legacyFile("Leg", ""), "https://", "https://svc:"+convertMarker+"@", 1))}))
	f.storedJob("0Afconvert0003", "deploy", archive(f.t, map[string]string{"namedCredentials/Other.namedCredential": legacyFile("Other", "")}))
	// A credential stored before Plan 104 at another path is found by its
	// root element; a manifest and a permission set that only name the types
	// hold no secret.
	f.storedJob("09Sconvert0006", "retrieve", archive(f.t, map[string]string{"creds/Leg.xml": legacyFile("Leg", convertMarker)}))
	f.storedJob("09Sconvert0007", "retrieve", archive(f.t, map[string]string{
		"package.xml": manifestOf("NamedCredential", "ExternalCredential", "PermissionSet"),
		opsPath:       setFile("Ops", accessEntry("Ext-P1", true)),
	}))
}

// convertState describes the rows the conversion touches, without ids or
// time stamps unless stamps is set (then only comparable on one tenant).
func (f fixture) convertState(stamps bool) string {
	f.t.Helper()
	names := "('Ext','Leg','Api','Bad','Miss','Junk','Ops','Admin')"
	queries := []string{
		"select coalesce(string_agg(name||':'||protocol||':'||revision, ',' order by name),'') from sc_setup.external_credentials where tenant_id=$1",
		"select coalesce(string_agg(name||':'||kind||':'||revision, ',' order by name),'') from sc_setup.named_credentials where tenant_id=$1",
		"select count(*)::text from sc_setup.external_credential_principals where tenant_id=$1",
		"select count(*)::text from sc_setup.named_credential_headers where tenant_id=$1",
		"select count(*)::text from sc_setup.credential_secrets where tenant_id=$1",
		"select count(*)::text from sc_setup.external_credential_principal_access where tenant_id=$1",
		"select coalesce(string_agg(type||'/'||full_name||'/'||sha256, ',' order by type,full_name),'') from sc_setup.metadata_components where tenant_id=$1 and full_name in " + names,
		"select coalesce(string_agg(type||'/'||full_name||'/'||md5(xml), ',' order by type,full_name),'') from sc_setup.metadata_remainders where tenant_id=$1 and full_name in " + names,
		"select coalesce(string_agg(id||'/'||(zip is null)::text, ',' order by id),'') from sc_setup.metadata_jobs where tenant_id=$1 and id like '%convert%'",
	}
	if stamps {
		queries = append(queries,
			"select coalesce(string_agg(id||'/'||key_id||'/'||changed_at::text, ',' order by id),'') from sc_setup.credential_secrets where tenant_id=$1",
			"select coalesce(string_agg(id, ',' order by id),'') from sc_setup.external_credential_principals where tenant_id=$1",
			"select coalesce(string_agg(type||'/'||full_name||'/'||sha256||'/'||modified_at::text, ',' order by type,full_name),'') from sc_setup.metadata_components where tenant_id=$1",
			"select coalesce(string_agg(type||'/'||full_name||'/'||md5(xml), ',' order by type,full_name),'') from sc_setup.metadata_remainders where tenant_id=$1",
			"select coalesce(string_agg(name||'/'||id, ',' order by name),'') from sc_setup.named_credentials where tenant_id=$1")
	}
	var out []string
	for _, q := range queries {
		out = append(out, f.scalar(q))
	}
	return strings.Join(out, "\n")
}

// TestConvertStoredCredentials: rows stored before Plan 104 go into the
// tables, the password is sealed, refused ones stay without their secrets
// (elements, URL parts and comments), an unreadable one is dropped, access
// entries become rows, retrieve zips holding a secret are cleared; one
// warning names what was not converted; a second run changes nothing (Plan
// 104 Task 10).
func TestConvertStoredCredentials(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	f.seedConversion()
	before := f.setupRevision()
	var logs logLines
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	if f.setupRevision() == before {
		t.Error("the conversion bumped no setup revision")
	}
	count := func(t *testing.T, want int, query string, args ...any) {
		t.Helper()
		if n := f.count("select count(*) from sc_setup."+query, args...); n != want {
			t.Errorf("%d, want %d: %s", n, want, query)
		}
	}
	t.Run("tables", func(t *testing.T) {
		count(t, 1, "external_credentials where tenant_id=$1 and name='Ext' and protocol='NoAuthentication'")
		count(t, 2, "external_credential_principals where tenant_id=$1")
		count(t, 1, "named_credentials where tenant_id=$1 and name='Leg' and kind='Legacy' and protocol='Password' and username='svc'")
		count(t, 1, "named_credentials where tenant_id=$1 and name='Api' and kind='SecuredEndpoint' and external_credential_id is not null")
		count(t, 1, "named_credential_headers where tenant_id=$1 and name='X-Trace'")
		count(t, 0, "named_credentials where tenant_id=$1 and name in ('Bad','Miss','Junk')")
		count(t, 1, "metadata_remainders where tenant_id=$1 and type='NamedCredential' and full_name='Leg' and strpos(xml,'someFutureField')>0")
	})
	t.Run("sealed password", func(t *testing.T) {
		same := false
		err := f.scoped(f.ctx, f.tenant, func(tx pgx.Tx) error {
			var id string
			if err := tx.QueryRow(f.ctx, "select id from sc_setup.named_credentials where tenant_id=$1 and name='Leg'", f.tenant).Scan(&id); err != nil {
				return err
			}
			value, found, err := credentials.ReadSecret(f.ctx, tx, ring, credkeys.Owner{Tenant: f.tenant, Kind: credkeys.OwnerNamedCredential, ID: id, Name: "Password"})
			same = found && bytes.Equal(value, []byte(convertMarker))
			return err
		})
		if err != nil || !same {
			t.Fatalf("the legacy password is not the stored one (matches: %v, error: %v)", same, err)
		}
	})
	t.Run("no marker", func(t *testing.T) {
		for _, query := range []string{
			"metadata_components where tenant_id=$1 and position(convert_to($2,'UTF8') in content)>0",
			"metadata_remainders where tenant_id=$1 and strpos(xml,$2)>0",
			"metadata_jobs where tenant_id=$1 and strpos(coalesce(result::text,''),$2)>0",
			"credential_secrets where tenant_id=$1 and position(convert_to($2,'UTF8') in ciphertext)>0",
		} {
			count(t, 0, query, convertMarker)
		}
		// The zips are compressed: each file is read and searched.
		f.noMarkerInZips(t)
	})
	t.Run("stored rows", func(t *testing.T) {
		count(t, 2, "metadata_components where tenant_id=$1 and type in ('NamedCredential','ExternalCredential')")
		// The refused one is kept with its secret elements emptied (so it
		// stays refused by oauthToken), its URL's host and path kept and its
		// digest matching its bytes.
		count(t, 1, `metadata_components where tenant_id=$1 and full_name='Bad' and strpos(convert_from(content,'UTF8'),$2)=0
 and strpos(convert_from(content,'UTF8'),'>tok<')=0 and strpos(convert_from(content,'UTF8'),'<oauthToken')>0 and strpos(convert_from(content,'UTF8'),'<password')>0
 and strpos(convert_from(content,'UTF8'),'bad.example.com/p')>0 and sha256=encode(sha256(content),'hex')`, convertMarker)
		for _, c := range []struct {
			kind, name string
			want       bool
		}{{"NamedCredential", "Bad", true}, {"NamedCredential", "miss", true}, {"NamedCredential", "Junk", false},
			{"NamedCredential", "Leg", false}, {"NamedCredential", "Api", false}, {"ExternalCredential", "Ext", false}} {
			if got := f.pending(c.kind, c.name); got != c.want {
				t.Errorf("Pending(%s %s) = %v", c.kind, c.name, got)
			}
		}
	})
	t.Run("access", func(t *testing.T) {
		if n := f.count(accessOf, "Ops"); n != 1 {
			t.Errorf("%d access rows on Ops", n)
		}
		count(t, 1, `external_credential_principal_access a join sc_setup.profiles p on (p.tenant_id,p.permission_set_id)=(a.tenant_id,a.permission_set_id)
 join sc_setup.external_credential_principals x on (x.tenant_id,x.id)=(a.tenant_id,a.principal_id) where a.tenant_id=$1 and p.name='System Administrator' and x.name='P2'`)
		count(t, 0, "metadata_remainders where tenant_id=$1 and strpos(xml,$2)>0", accessTag)
		count(t, 1, "metadata_remainders where tenant_id=$1 and type='Profile' and full_name='Admin' and strpos(xml,'userLicense')>0")
	})
	t.Run("zips", func(t *testing.T) {
		for _, c := range []struct {
			id      string
			cleared bool
		}{{"09Sconvert0001", true}, {"09Sconvert0002", false}, {"0Afconvert0003", false}, {"09Sconvert0004", false}, {"09Sconvert0005", true},
			{"09Sconvert0006", true}, {"09Sconvert0007", false}} {
			count(t, 1, "metadata_jobs where tenant_id=$1 and id=$2 and (zip is null)=$3", c.id, c.cleared)
		}
	})
	t.Run("warning", func(t *testing.T) {
		lines := logs.take()
		if len(lines) != 1 {
			t.Fatalf("%d warning lines, want 1", len(lines))
		}
		line := lines[0]
		if strings.Contains(line, convertMarker) || strings.HasPrefix(line, "throttle:") {
			t.Fatal("the warning holds the marker or starts with throttle:")
		}
		// The dropped part is followed by the applied one, so it names
		// Gone-P9 alone.
		for _, want := range []string{`kept as stored without its secrets, not converted (enter them again): NamedCredential "Bad"`, `NamedCredential "Miss"`,
			`principal access entries dropped: PermissionSet "Ops": "Gone-P9"; `, `dropped, could not be read: NamedCredential "Junk"`,
			`principal access applied: PermissionSet "Ops": "Ext-P1" (enabled), Profile "Admin": "Ext-P2" (enabled)`} {
			if !strings.Contains(line, want) {
				t.Errorf("the warning lacks %s: %s", want, line)
			}
		}
		for _, converted := range []string{`"Leg"`, `"Api"`} {
			if strings.Contains(line, converted) {
				t.Errorf("the warning names %s: %s", converted, line)
			}
		}
	})
	t.Run("second run", func(t *testing.T) {
		state, revision := f.convertState(true), f.setupRevision()
		if err := f.convert(ring, &logs); err != nil {
			t.Fatal(err)
		}
		if f.convertState(true) != state || f.setupRevision() != revision {
			t.Fatal("a second run changed rows or the setup revision")
		}
	})
}

// TestConvertWithoutKey: without a key the tables fill, the password stays
// in the stored row, which Pending reports, and the warning names the
// credential without the value; a run with a key seals it and drops the row.
func TestConvertWithoutKey(t *testing.T) {
	f := setup(t)
	f.storedComponent("NamedCredential", "Leg", legacyFile("Leg", convertMarker))
	var logs logLines
	if err := f.convert(nil, &logs); err != nil {
		t.Fatal(err)
	}
	// The marker is passed only to a query that uses it.
	count := func(query string) int {
		t.Helper()
		if strings.Contains(query, "$2") {
			return f.count("select count(*) from sc_setup."+query, convertMarker)
		}
		return f.count("select count(*) from sc_setup." + query)
	}
	for _, c := range []struct {
		want  int
		query string
	}{
		{1, "named_credentials where tenant_id=$1 and name='Leg' and kind='Legacy'"},
		{0, "credential_secrets where tenant_id=$1"},
		{1, "metadata_components where tenant_id=$1 and full_name='Leg' and position(convert_to($2,'UTF8') in content)>0"},
		{1, "metadata_remainders where tenant_id=$1 and full_name='Leg' and strpos(xml,'someFutureField')>0 and strpos(xml,$2)=0"},
	} {
		if n := count(c.query); n != c.want {
			t.Errorf("%d, want %d: %s", n, c.want, c.query)
		}
	}
	if !f.pending("NamedCredential", "Leg") {
		t.Error("Pending is false while the password is stored")
	}
	lines := logs.take()
	if len(lines) != 1 || strings.Contains(lines[0], convertMarker) {
		t.Fatalf("%d warning lines, or the marker in one", len(lines))
	}
	if !strings.Contains(lines[0], `NamedCredential "Leg"`) || !strings.Contains(lines[0], credkeys.EnvKeys) {
		t.Errorf("the warning: %s", lines[0])
	}
	state, revision := f.convertState(true), f.setupRevision()
	if err := f.convert(nil, &logs); err != nil {
		t.Fatal(err)
	}
	if f.convertState(true) != state || f.setupRevision() != revision || len(logs.take()) != 1 {
		t.Fatal("a second run without a key changed rows or did not warn once")
	}
	if err := f.convert(credentialRing(t), &logs); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		want  int
		query string
	}{
		{1, "credential_secrets where tenant_id=$1 and named_credential_id is not null"},
		{0, "metadata_components where tenant_id=$1 and type='NamedCredential'"},
		{0, "metadata_components where tenant_id=$1 and position(convert_to($2,'UTF8') in content)>0"},
		{0, "metadata_remainders where tenant_id=$1 and strpos(xml,$2)>0"},
		{0, "credential_secrets where tenant_id=$1 and position(convert_to($2,'UTF8') in ciphertext)>0"},
	} {
		if n := count(c.query); n != c.want {
			t.Errorf("with a key: %d, want %d: %s", n, c.want, c.query)
		}
	}
	if f.pending("NamedCredential", "Leg") {
		t.Error("Pending after the conversion with a key")
	}
	if lines := logs.take(); len(lines) != 0 {
		t.Errorf("%d warning lines after a full conversion", len(lines))
	}
}
