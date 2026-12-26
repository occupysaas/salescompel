package mdapi

import (
	"strings"
	"testing"
)

// TestSplitCredentialParseErrorHidesContent: the XML decoder quotes the text
// after a raw "&" ("invalid character entity &..."), so a malformed credential
// file would put part of a password into the deploy message (Plan 104). A
// file that is or may be a credential, known by its type, its path or its
// bytes (also an email template's meta file), gets a fixed problem with the
// line and column; other files keep the decoder's text. The type and path
// cases use bytes that name neither type, so each reaches one route only.
func TestSplitCredentialParseErrorHidesContent(t *testing.T) {
	t.Parallel()
	const marker = "Plan104ParseMarker"
	bad := []byte("<NamedCredential>\n<password>Pa&ss" + marker + "</password>\n</NamedCredential>")
	neutral := []byte("<Thing>\n<password>Pa&ss" + marker + "</password>\n</Thing>")
	typed := Package{Types: []PackageType{{Name: "NamedCredential", Members: []string{"Leg", "Moved"}}, {Name: "ExternalCredential", Members: []string{"Ext"}}}}
	for _, c := range []struct {
		name, file string
		manifest   Package
		data       []byte
	}{
		{"typed by manifest and folder", "namedCredentials/Leg.namedCredential", typed, neutral},
		{"folder without manifest", "namedCredentials/Leg.namedCredential", Package{}, neutral},
		{"external credential folder", "externalCredentials/Ext.externalCredential", Package{}, neutral},
		{"folder in other case", "NAMEDCREDENTIALS/Leg.xml", Package{}, neutral},
		{"typed by manifest member only", "other/Moved.xml", typed, neutral},
		{"typed by its bytes only", "creds/Leg.namedCredential-meta.xml", Package{}, bad},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cs, ms := Split(&Archive{Manifest: c.manifest, Files: map[string][]byte{c.file: c.data}})
			if len(cs) != 0 || len(ms) != 1 {
				t.Fatalf("components %d, messages %d", len(cs), len(ms))
			}
			m := ms[0]
			if m.Problem != "Error parsing file: the file is not well-formed XML" || m.LineNumber != 2 || m.ColumnNumber == 0 || m.ProblemType != "Error" {
				t.Fatalf("problem %q line %d column %d", m.Problem, m.LineNumber, m.ColumnNumber)
			}
			if strings.Contains(m.Problem, marker) {
				t.Fatal("the problem quotes the file")
			}
		})
	}
	t.Run("email template meta file naming a credential", func(t *testing.T) {
		t.Parallel()
		_, ms := Split(&Archive{Files: map[string][]byte{"email/f/Leg.email-meta.xml": bad, "email/f/Leg.email": []byte("body")}})
		if len(ms) != 1 || ms[0].Problem != "Error parsing file: the file is not well-formed XML" || strings.Contains(ms[0].Problem, marker) {
			t.Fatalf("%+v", ms)
		}
	})
	t.Run("other types keep the decoder text", func(t *testing.T) {
		t.Parallel()
		_, ms := Split(&Archive{Files: map[string][]byte{"objects/Account.object": []byte("<CustomObject>\n<label>A&B</label>\n</CustomObject>")}})
		if len(ms) != 1 || !strings.Contains(ms[0].Problem, "invalid character entity") {
			t.Fatalf("%+v", ms)
		}
	})
}

func TestCredentialPath(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"namedCredentials/A.namedCredential":       true,
		"x/ExternalCredentials/A.xml":              true,
		"other/A.NAMEDCREDENTIAL":                  true,
		`namedCredentials\A.xml`:                   true,
		"other/A.externalCredential-meta.xml":      false,
		"objects/namedCredentials.object":          false,
		"namedCredentialsX/A.namedCredentialX.xml": false,
	} {
		if got := CredentialPath(name); got != want {
			t.Errorf("CredentialPath(%q) = %v", name, got)
		}
	}
}
