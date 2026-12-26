package metadeploy

import (
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/credentials"
	"salescompel/internal/mdapi"
)

// customExtFile is a Custom External Credential with a header, a parameter,
// a principal and an element SalesCompel doesn't know.
func customExtFile() string {
	return xmlHead + `<ExternalCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Ext</label><description>Orders API</description>` +
		`<authenticationProtocol>Custom</authenticationProtocol><someFutureSetting>kept</someFutureSetting>` +
		`<externalCredentialParameters><parameterName>X-Key</parameterName><parameterType>AuthHeader</parameterType><parameterValue>{!$Credential.Ext.Key}</parameterValue><sequenceNumber>1</sequenceNumber></externalCredentialParameters>` +
		`<externalCredentialParameters><parameterName>Region</parameterName><parameterType>AuthParameter</parameterType><parameterValue>eu</parameterValue></externalCredentialParameters>` +
		`<externalCredentialParameters><parameterName>P1</parameterName><parameterType>NamedPrincipal</parameterType><principal>Ops</principal><sequenceNumber>2</sequenceNumber></externalCredentialParameters>` +
		`</ExternalCredential>`
}

func (f fixture) credExec(query string, args ...any) {
	f.t.Helper()
	if tag, err := f.Pool.Exec(f.ctx, query, args...); err != nil || tag.RowsAffected() != 1 {
		f.t.Fatal(tag, err)
	}
}

// parsedNamed and parsedExternal are a file's model without the checked
// header formulas, for comparing a deployed file with its retrieve.
func parsedNamed(t *testing.T, name, raw string) (*credentials.NamedCredential, int) {
	t.Helper()
	n, err := mdapi.ParseTree(name, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	nc, secrets, _, err := credentials.ParseNamedCredential(name, n)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	for i := range nc.Headers {
		nc.Headers[i].Checked = nil
	}
	return nc, len(secrets)
}

func parsedExternal(t *testing.T, name, raw string) *credentials.ExternalCredential {
	t.Helper()
	n, err := mdapi.ParseTree(name, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	ec, _, err := credentials.ParseExternalCredential(name, n)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	for i := range ec.Parameters {
		ec.Parameters[i].Checked = nil
	}
	return ec
}

// TestCredentialRetrieve: retrieve is generated from the tables merged with
// the remainder, carries no secret, shows a table change, and strips a
// component stored before Plan 104 (D104-25). The retrieve job behind export
// (platform/export.go runs the same RunOnceTenant) keeps no secret either.
func TestCredentialRetrieve(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	sent := map[string]string{extPath: customExtFile(), apiPath: apiFile("Ext"), legPath: legacyFile("Leg", credMarker)}
	files := map[string]string{}
	for k, v := range sent {
		files[k] = v
	}
	mustSucceed(t, f.credentialDeploy(files, rollbackOnError))
	old := xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Old</label><endpoint>https://old.example.com</endpoint>` +
		`<username>svc</username><password>` + credMarker + `</password><oauthRefreshToken>` + credMarker + `</oauthRefreshToken><Detail><clientSecret>` + credMarker + `</clientSecret></Detail></NamedCredential>`
	f.storedComponent("NamedCredential", "Old", old)
	const oldPath = "x/Old" // storedComponent's path

	a, r := f.retrieve(member("NamedCredential", "*"), member("ExternalCredential", "*"))
	if len(r.Messages) != 0 {
		t.Fatalf("messages %+v", r.Messages)
	}
	for path, raw := range a.Files {
		if strings.Contains(string(raw), credMarker) || strings.Contains(strings.ToLower(string(raw)), "<password") {
			t.Errorf("%s holds a secret element or the marker", path)
		}
	}
	got := map[string]string{}
	for _, p := range []string{extPath, apiPath, legPath, oldPath} {
		raw, ok := a.Files[p]
		if !ok {
			t.Fatalf("no %s in %v", p, r.FileProperties)
		}
		got[p] = string(raw)
	}
	if want, have := parsedExternal(t, "Ext", sent[extPath]), parsedExternal(t, "Ext", got[extPath]); !reflect.DeepEqual(want, have) {
		t.Errorf("Ext: sent %+v, retrieved %+v", want, have)
	}
	wantAPI, _ := parsedNamed(t, "Api", sent[apiPath])
	if haveAPI, _ := parsedNamed(t, "Api", got[apiPath]); !reflect.DeepEqual(wantAPI, haveAPI) {
		t.Errorf("Api: sent %+v, retrieved %+v", wantAPI, haveAPI)
	}
	wantLeg, sentSecrets := parsedNamed(t, "Leg", sent[legPath])
	haveLeg, gotSecrets := parsedNamed(t, "Leg", got[legPath])
	if !reflect.DeepEqual(wantLeg, haveLeg) || sentSecrets != 1 || gotSecrets != 0 {
		t.Errorf("Leg: secrets sent %d retrieved %d; equal %t", sentSecrets, gotSecrets, reflect.DeepEqual(wantLeg, haveLeg))
	}
	for p, kept := range map[string]string{extPath: "<someFutureSetting>kept</someFutureSetting>", legPath: "<someFutureField>kept</someFutureField>",
		oldPath: "<username>svc</username>"} {
		if !strings.Contains(got[p], kept) {
			t.Errorf("%s lost %s:\n%s", p, kept, got[p])
		}
	}
	if !strings.Contains(got[oldPath], "<Detail>") {
		t.Error("the stored file lost an element without a secret name")
	}
	for _, query := range []string{
		"metadata_jobs where tenant_id=$1 and kind='retrieve' and strpos(coalesce(result::text,''),$2)>0",
		"metadata_jobs where tenant_id=$1 and kind='retrieve' and position(convert_to($2,'UTF8') in coalesce(zip,''::bytea))>0",
	} {
		if f.count("select count(*) from sc_setup."+query, credMarker) != 0 {
			t.Errorf("marker found: %s", query)
		}
	}

	// A Setup change to the tables shows up on the next retrieve.
	f.credExec("update sc_setup.named_credentials set label='Changed' where tenant_id=$1 and name='Api'", f.tenant)
	f.credExec("update sc_setup.external_credential_principals set sequence_number=7 where tenant_id=$1 and name='P1'", f.tenant)
	a, _ = f.retrieve(member("NamedCredential", "Api"), member("ExternalCredential", "Ext"))
	if nc, _ := parsedNamed(t, "Api", string(a.Files[apiPath])); nc.Label != "Changed" {
		t.Errorf("label %q after the table change", nc.Label)
	}
	if ec := parsedExternal(t, "Ext", string(a.Files[extPath])); len(ec.Principals) != 1 || ec.Principals[0].Sequence != 7 {
		t.Errorf("principals %+v after the table change", ec.Principals)
	}

	desc, err := DescribeMetadata(f.ctx, f.Pool, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[string]string{}
	for _, o := range desc.MetadataObjects {
		dirs[o.XMLNameValue] = o.DirectoryName + "/" + o.Suffix
	}
	if dirs["NamedCredential"] != "namedCredentials/namedCredential" || dirs["ExternalCredential"] != "externalCredentials/externalCredential" {
		t.Errorf("describe %q %q", dirs["NamedCredential"], dirs["ExternalCredential"])
	}
}

// TestCredentialCheck: the dry run reads each credential's facts without a
// key, and nothing it keeps holds a sent password (D104-11).
func TestCredentialCheck(t *testing.T) {
	f := setup(t)
	files := map[string]string{
		"package.xml": manifestOf("ExternalCredential", "NamedCredential"),
		extPath:       extFile("Basic", "P1"),
		"externalCredentials/Open.externalCredential": extFile("NoAuthentication"),
		legPath:                                 legacyFile("Leg", credMarker),
		"namedCredentials/Bare.namedCredential": legacyFile("Bare", ""),
		// Outside a credential folder: Split types it by its root element.
		"notes/Copy.xml":                        legacyFile("Copy", credMarker),
		"namedCredentials/Priv.namedCredential": xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Priv</label><namedCredentialType>PrivateEndpoint</namedCredentialType><password>` + credMarker + `</password></NamedCredential>`,
	}
	r := f.check(archive(t, files))
	want := map[string]CredentialFacts{
		"ExternalCredential/Ext":  {SecretsNeeded: true},
		"ExternalCredential/Open": {},
		"NamedCredential/Leg":     {},
		"NamedCredential/Bare":    {SecretsNeeded: true},
		"NamedCredential/Priv":    {Refusal: "Unsupported namedCredentialType: PrivateEndpoint", Unsupported: true},
	}
	for key, w := range want {
		kind, name, _ := strings.Cut(key, "/")
		c := checked(t, r, kind, name)
		if c.Credential == nil || *c.Credential != w {
			t.Errorf("%s: facts %+v, want %+v", key, c.Credential, w)
		}
		if (w.Refusal != "") != (c.Outcome == OutcomeFailed) {
			t.Errorf("%s: outcome %s", key, c.Outcome)
		}
		if c.Component.Node != nil && strings.Contains(string(c.Component.Node.Marshal()), credMarker) {
			t.Errorf("%s: the checked component holds the marker", key)
		}
	}
	for path, raw := range r.Files {
		if strings.Contains(string(raw), credMarker) {
			t.Errorf("%s holds the marker", path)
		}
	}
	if _, ok := r.Files[legPath]; !ok {
		t.Error("the legacy file is gone from the checked files")
	}
}

// TestStripCheckedCredentials: a credential file is stripped wherever it
// lies, one that can't be read is dropped, and any other file stays byte
// for byte, also when it names a credential (D104-25).
func TestStripCheckedCredentials(t *testing.T) {
	t.Parallel()
	flow := `<Flow><description>Calls NamedCredential Api</description><apiToken>keep</apiToken></Flow>`
	files := map[string][]byte{
		"namedcredentials/Low.namedCredential": []byte(legacyFile("Low", credMarker)),
		"notes/Copy.txt":                       []byte(legacyFile("Copy", credMarker)),
		"notes/Bad.txt":                        []byte("<NamedCredential><password>" + credMarker + "</password>"),
		"weird/Comp.bin":                       []byte("<Other><password>" + credMarker + "</password></Other>"),
		"flows/F.flow":                         []byte(flow),
		"objects/A.object":                     []byte("<CustomObject><secretField>x</secretField></CustomObject>"),
	}
	cs := []Checked{{Component: mdapi.Component{Type: "NamedCredential", FullName: "Comp", FileName: "weird/Comp.bin"}}}
	stripCheckedCredentials(cs, files)
	for name, raw := range files {
		if strings.Contains(string(raw), credMarker) {
			t.Errorf("%s holds the marker", name)
		}
	}
	if _, ok := files["notes/Bad.txt"]; ok {
		t.Error("a credential file that can't be read was kept")
	}
	if string(files["flows/F.flow"]) != flow || string(files["objects/A.object"]) != "<CustomObject><secretField>x</secretField></CustomObject>" {
		t.Error("a file that is no credential changed")
	}
	if !strings.Contains(string(files["notes/Copy.txt"]), "<username>svc</username>") {
		t.Error("the stripped copy lost its other elements")
	}
}
