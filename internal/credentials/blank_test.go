package credentials

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

// The tests here print which marker was found or which element is missing,
// never the file: it holds the markers that stand for secrets.

func parseNamedFile(t *testing.T, raw string) *mdapi.Node {
	t.Helper()
	n, err := mdapi.ParseTree("namedCredentials/Bad.namedCredential", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestBlankSecrets: secret elements and attributes stay, empty, at any
// depth; a refused file stays refused by the same element; the input is
// not changed.
func TestBlankSecrets(t *testing.T) {
	t.Parallel()
	raw := `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Bad</label><endpoint>https://bad.example.com</endpoint>` +
		`<principalType>NamedUser</principalType><protocol>Password</protocol><oauthToken>tok-1</oauthToken><password>pw-1</password>` +
		`<extra Secret="at-1"><clientSecret><v>cs-1</v></clientSecret></extra></NamedCredential>`
	n := parseNamedFile(t, raw)
	_, _, _, before := ParseNamedCredential("Bad", n)
	out := string(BlankSecrets(n).Marshal())
	for _, value := range []string{"tok-1", "pw-1", "at-1", "cs-1"} {
		if strings.Contains(out, value) {
			t.Errorf("marker %s is left", value)
		}
	}
	for _, element := range []string{"<oauthToken", "<password", "<clientSecret", "Secret=", "<label>Bad</label>", "https://bad.example.com"} {
		if !strings.Contains(out, element) {
			t.Errorf("%s is gone", element)
		}
	}
	if !strings.Contains(string(n.Marshal()), "pw-1") {
		t.Error("the input was changed")
	}
	_, _, _, after := ParseNamedCredential("Bad", parseNamedFile(t, out))
	if before == nil || after == nil || refusalText(before) != refusalText(after) {
		t.Error("the refusal changed")
	}
}

// TestBlankSecretsURL: a URL's user name and password, query and fragment
// go from element text and attribute values; the file stays refused for
// the same reason, and a second pass changes nothing.
func TestBlankSecretsURL(t *testing.T) {
	t.Parallel()
	raw := `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Bad</label>` +
		`<endpoint>https://svcmark:pwmark@bad.example.com/p?api_key=keymark#fragmark</endpoint>` +
		`<principalType>Anonymous</principalType><extra href=" https://u:attrmark@x.example.com/q "/></NamedCredential>`
	n := parseNamedFile(t, raw)
	_, _, _, before := ParseNamedCredential("Bad", n)
	out := string(BlankSecrets(n).Marshal())
	for _, value := range []string{"svcmark", "pwmark", "keymark", "fragmark", "attrmark"} {
		if strings.Contains(out, value) {
			t.Errorf("marker %s is left", value)
		}
	}
	for _, kept := range []string{"bad.example.com/p", "x.example.com/q"} {
		if !strings.Contains(out, kept) {
			t.Errorf("%s is gone", kept)
		}
	}
	blank := parseNamedFile(t, out)
	_, _, _, after := ParseNamedCredential("Bad", blank)
	if before == nil || after == nil || refusalText(before) != refusalText(after) {
		t.Error("the refusal changed")
	}
	if again := string(BlankSecrets(blank).Marshal()); again != out {
		t.Error("a second pass changed the file")
	}
	for _, c := range []struct {
		what, value, want string // want "" means emptied
	}{
		{"plain text", "kept as it is", "kept as it is"},
		{"no secret", "https://h.example.com/p", "https://h.example.com/p"},
		{"empty query", "https://h.example.com/p?", "https://h.example.com/p?"},
		{"query", "https://h.example.com/p?k=v", "https://h.example.com/p?"},
		{"fragment", "https://h.example.com/p#f", "https://h.example.com/p#"},
		{"user name", "https://u@h.example.com/p", "https://@h.example.com/p"},
		{"bad escape", "https://h.example.com/%zz", ""},
	} {
		if got := blankURL(c.value); got != c.want {
			t.Errorf("%s: not as expected", c.what)
		}
	}
}

// TestHoldsSecret: only the form a retrieve since Plan 104 writes holds no
// secret; a URL with a user name or a query in that form still holds one.
func TestHoldsSecret(t *testing.T) {
	t.Parallel()
	head := `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Leg</label><endpoint>`
	tail := `</endpoint><principalType>NamedUser</principalType><protocol>Password</protocol><username>svc</username><someFutureField>kept</someFutureField>`
	file := func(endpoint, more string) string { return head + endpoint + tail + more + "</NamedCredential>" }
	// written is the form a retrieve since Plan 104 writes of a file.
	written := func(raw string) []byte { return WithoutSecrets(parseNamedFile(t, raw)).Marshal() }
	plain := "https://legacy.example.com"
	for _, c := range []struct {
		what string
		raw  []byte
		want bool
	}{
		{"userinfo URL", written(file("https://u:p@legacy.example.com", "")), true},
		{"query URL", written(file("https://legacy.example.com/?k=v", "")), true},
		{"comment", []byte(file(plain, "<!-- pw=commentmark -->")), true},
		{"password element", parseNamedFile(t, file(plain, "<password>pwmark</password>")).Marshal(), true},
		{"other formatting", []byte(file(plain, "")), true},
		{"retrieve form", written(file(plain, "<password>pwmark</password>")), false},
	} {
		if got := HoldsSecret(c.raw, parseNamedFile(t, string(c.raw))); got != c.want {
			t.Errorf("%s: HoldsSecret = %v", c.what, got)
		}
	}
	// The retrieve's form of an accepted file is accepted and stable.
	raw := written(file(plain, ""))
	n := parseNamedFile(t, string(raw))
	if _, _, _, err := ParseNamedCredential("Leg", n); err != nil {
		t.Error("the retrieve's form is refused")
	}
	if string(WithoutSecrets(n).Marshal()) != string(raw) {
		t.Error("the retrieve's form is not stable")
	}
}

func refusalText(err error) string {
	if r, ok := err.(*Refusal); ok {
		return r.Message
	}
	return err.Error()
}

// TestURLNotOneURL: a text with "://" that url.Parse would take as a
// relative path, or with a second URL or a space in its path, is not
// trusted: BlankSecrets empties it and HoldsSecret counts it.
func TestURLNotOneURL(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"a/b https://u:pwmark@h.example.com/", "https://a.example.com/x https://u:pwmark@b.example.com/", "https://a.example.com/x\thttps://b.example.com/pwmark", "https://a.example.com/x,https://u:pwmark@b.example.com/", "a/b,https://u:pwmark@h.example.com/", "//h.example.com/pwmark://x", "https:/h.example.com/pwmark://x"} {
		if blankURL(text) != "" {
			t.Errorf("case %d: not emptied", len(text))
		}
		if !secretURL(text) {
			t.Errorf("case %d: not counted as a secret", len(text))
		}
	}
	for _, text := range []string{"https://ok.example.com/p", "  https://ok.example.com/p  "} {
		if blankURL(text) != text || secretURL(text) {
			t.Errorf("plain URL %q changed or counted", text)
		}
	}
}
