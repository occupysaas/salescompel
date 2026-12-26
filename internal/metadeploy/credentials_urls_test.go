package metadeploy

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/credentials"
	"salescompel/internal/mdapi"
)

// urlMarker stands for a secret in a URL's user name and password, query
// and fragment; tests print only whether it was found.
const urlMarker = "URLMARK-104-7f3e"

// secretURLText is a URL with urlMarker in its user name and password, its
// query and its fragment, on host and path at.
func secretURLText(at string) string {
	return "https://" + urlMarker + "u:" + urlMarker + "p@" + at + "?k=" + urlMarker + "q#" + urlMarker + "f"
}

// cleanLink is the URL secretURLText("link.example.com/a") leaves when its
// secrets are stripped.
const cleanLink = "https://link.example.com/a"

// futureLink is an element SalesCompel doesn't know, kept in the remainder,
// holding link.
func futureLink(link string) string {
	return "<someFutureLink>" + link + "</someFutureLink>"
}

// linkedFile is a Legacy credential with a plain endpoint and
// futureLink(link).
func linkedFile(name, link string) string {
	return xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>` + name + `</label><namedCredentialType>Legacy</namedCredentialType>` +
		`<endpoint>https://legacy.example.com</endpoint><principalType>Anonymous</principalType>` + futureLink(link) + "</NamedCredential>"
}

// TestCredentialURLSecrets: a deploy refuses a URL secret in an element kept
// in the remainder, naming the element only; a URL secret in a remainder row
// or a component stored before Plan 104 is not retrieved and not kept by the
// dry run; scheme, host and path stay, and the retrieved files and the
// stored retrieve zip are in the form credentials.HoldsSecret counts as clean.
func TestCredentialURLSecrets(t *testing.T) {
	f := setup(t)
	secretLink := secretURLText("link.example.com/a")

	t.Run("deploy", func(t *testing.T) {
		r := f.credentialDeploy(map[string]string{"namedCredentials/Refused.namedCredential": linkedFile("Refused", secretLink)}, rollbackOnError)
		problems := problemsOf(r)
		if r.Success || !strings.Contains(problems, "Invalid someFutureLink") {
			t.Errorf("deploy succeeded %t; problems name someFutureLink %t", r.Success, strings.Contains(problems, "someFutureLink"))
		}
		if strings.Contains(problems, urlMarker) || strings.Contains(r.ErrorMessage, urlMarker) {
			t.Error("a deploy message holds the marker")
		}
		for _, table := range []string{"named_credentials where tenant_id=$1 and name='Refused'", "metadata_remainders where tenant_id=$1 and full_name='Refused'",
			"metadata_components where tenant_id=$1 and full_name='Refused'"} {
			if n := f.count("select count(*) from sc_setup." + table); n != 0 {
				t.Errorf("%d rows in %s", n, table)
			}
		}
		mustSucceed(t, f.credentialDeploy(map[string]string{"namedCredentials/Linked.namedCredential": linkedFile("Linked", cleanLink)}, rollbackOnError))
		if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='NamedCredential' and full_name='Linked' and strpos(xml,$2)>0", cleanLink); n != 1 {
			t.Errorf("%d remainder rows keep the link", n)
		}
	})

	t.Run("retrieve", func(t *testing.T) {
		// A remainder row and a component stored before Plan 104 that hold a
		// URL secret anyway lose it on the way out.
		f.credExec("update sc_setup.metadata_remainders set xml=replace(xml,$2,$3) where tenant_id=$1 and type='NamedCredential' and full_name='Linked'",
			f.tenant, cleanLink, secretLink)
		f.storedComponent("NamedCredential", "OldUrl", xmlHead+`<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>OldUrl</label>`+
			`<endpoint>`+secretURLText("old.example.com/p")+`</endpoint><principalType>Anonymous</principalType>`+futureLink(secretLink)+`</NamedCredential>`)
		a, r := f.retrieve(member("NamedCredential", "*"))
		if len(r.Messages) != 0 {
			t.Fatalf("messages %+v", r.Messages)
		}
		found := map[string]bool{futureLink(cleanLink): false, "<endpoint>https://old.example.com/p</endpoint>": false}
		credentialFiles := 0
		for path, raw := range a.Files {
			text := string(raw)
			if strings.Contains(text, urlMarker) {
				t.Errorf("%s holds the marker", path)
			}
			if !strings.Contains(text, "NamedCredential") || path == "package.xml" {
				continue
			}
			n, err := mdapi.ParseTree(path, raw)
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			if credentials.HoldsSecret(raw, n) {
				t.Errorf("%s is not in the clean retrieve form", path)
			}
			credentialFiles++
			for kept := range found {
				found[kept] = found[kept] || strings.Contains(text, kept)
			}
		}
		for kept, ok := range found {
			if !ok {
				t.Errorf("no retrieved file holds %s", kept)
			}
		}
		// Linked, from its tables, and OldUrl, stored before Plan 104.
		if credentialFiles != 2 {
			t.Errorf("%d credential files retrieved, want 2", credentialFiles)
		}
		if n := f.count("select count(*) from sc_setup.metadata_jobs where tenant_id=$1 and kind='retrieve' and strpos(coalesce(result::text,''),$2)>0", urlMarker); n != 0 {
			t.Errorf("%d retrieve job results hold the marker", n)
		}
		f.checkStoredZips(t)
	})

	t.Run("dry run", func(t *testing.T) {
		files := map[string]string{}
		files["package.xml"] = manifestOf("NamedCredential")
		files["namedCredentials/Fresh.namedCredential"] = linkedFile("Fresh", secretLink)
		files["namedCredentials/BadUrl.namedCredential"] = xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>BadUrl</label>` +
			`<endpoint>` + secretURLText("bad.example.com/p") + `</endpoint></NamedCredential>`
		// Outside a credential folder: Split types it by its root element.
		files["notes/Copy.xml"] = linkedFile("Copy", secretLink)
		r := f.check(archive(t, files))
		for _, name := range []string{"Fresh", "BadUrl"} {
			c := checked(t, r, "NamedCredential", name)
			if c.Outcome != OutcomeFailed {
				t.Errorf("%s: outcome %s", name, c.Outcome)
			}
			if c.Component.Node != nil && strings.Contains(string(c.Component.Node.Marshal()), urlMarker) {
				t.Errorf("%s: the checked component holds the marker", name)
			}
			if c.Credential == nil || c.Credential.Refusal == "" || strings.Contains(c.Credential.Refusal, urlMarker) {
				t.Errorf("%s: no refusal, or one that holds the marker", name)
			}
			for _, m := range c.Messages {
				if strings.Contains(m.Problem, urlMarker) {
					t.Errorf("%s: a message holds the marker", name)
				}
			}
		}
		for path, raw := range r.Files {
			if strings.Contains(string(raw), urlMarker) {
				t.Errorf("%s holds the marker", path)
			}
		}
		if raw := string(r.Files["namedCredentials/Fresh.namedCredential"]); !strings.Contains(raw, futureLink(cleanLink)) {
			t.Error("the checked file lost the link's host and path")
		}
	})
}

// TestConvertKeptURLSecrets: a stored row whose kept element holds a URL
// with a user name stays refused once blanked, so it is kept blanked and
// named; one whose kept attribute holds text with :// that is not one URL
// would be accepted once blanked (the text becomes ""), so it is dropped and
// named by design. No log line holds the marker; a second run changes
// nothing.
func TestConvertKeptURLSecrets(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	stored := func(name, more string) string {
		return xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>` + name + `</label><namedCredentialType>Legacy</namedCredentialType>` +
			`<endpoint>https://legacy.example.com</endpoint><principalType>Anonymous</principalType>` + more + `</NamedCredential>`
	}
	f.storedComponent("NamedCredential", "LinkA", stored("LinkA", futureLink("https://u:"+urlMarker+"@link.example.com/a")))
	f.storedComponent("NamedCredential", "LinkB", stored("LinkB", `<someFutureRef schemaLocation="ns https://h.example.com/`+urlMarker+`"/>`))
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
	count(1, "metadata_components where tenant_id=$1 and type='NamedCredential' and full_name='LinkA' and strpos(convert_from(content,'UTF8'),$2)=0"+
		" and strpos(convert_from(content,'UTF8'),'https://@link.example.com/a')>0", urlMarker)
	count(0, "metadata_components where tenant_id=$1 and full_name='LinkB'")
	count(0, "named_credentials where tenant_id=$1")
	count(0, "metadata_remainders where tenant_id=$1 and type='NamedCredential'")
	lines := logs.take()
	if len(lines) != 1 || strings.Contains(lines[0], urlMarker) {
		t.Fatalf("%d warning lines, or the marker in one", len(lines))
	}
	for _, want := range []string{`kept as stored without its secrets, not converted (enter them again): NamedCredential "LinkA"`,
		`dropped, emptying its secrets would change what it converts to (deploy it again): NamedCredential "LinkB"`} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("the warning lacks %s: %s", want, lines[0])
		}
	}
	state, revision := f.convertState(true), f.setupRevision()
	if err := f.convert(ring, &logs); err != nil {
		t.Fatal(err)
	}
	if f.convertState(true) != state || f.setupRevision() != revision {
		t.Error("a second run changed the state or the setup revision")
	}
	for _, line := range logs.take() {
		if strings.Contains(line, urlMarker) {
			t.Error("a second-run warning holds the marker")
		}
	}
}

// checkStoredZips reads every stored retrieve zip of the tenant back, entry
// by entry: none holds urlMarker, and none counts as holding a secret
// (zipHoldsSecret), so a later conversion keeps them.
func (f fixture) checkStoredZips(t *testing.T) {
	t.Helper()
	rows, err := f.Pool.Query(f.ctx, "select zip from sc_setup.metadata_jobs where tenant_id=$1 and kind='retrieve' and zip is not null", f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	zips, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil || len(zips) == 0 {
		t.Fatalf("%d stored zips: %v", len(zips), err)
	}
	for i, z := range zips {
		zr, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range zr.File {
			rc, err := e.Open()
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(body, []byte(urlMarker)) {
				t.Errorf("zip %d: %s holds the marker", i, e.Name)
			}
		}
		if zipHoldsSecret(z) {
			t.Errorf("zip %d counts as holding a secret", i)
		}
	}
}
