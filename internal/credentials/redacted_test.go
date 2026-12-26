package credentials

import (
	"strings"
	"testing"
)

// TestRedacted: secret elements and attributes go, and every URL, in element
// text or an attribute, loses its user name and password, query and
// fragment with their marks; scheme, host and path stay. The result is in
// the form HoldsSecret counts as clean, and the input is not changed.
func TestRedacted(t *testing.T) {
	t.Parallel()
	raw := `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Bad</label>` +
		`<endpoint>https://u:p4ss@h.example/p?token=x#frag</endpoint><principalType>NamedUser</principalType>` +
		`<protocol>Password</protocol><password>pwmark</password>` +
		`<extra href="https://au:attrmark@a.example/q?k=attrq#attrf" clientSecret="csmark"><link>a/b https://u:twomark@b.example/</link></extra>` +
		`<plain>https://ok.example.com/z</plain></NamedCredential>`
	n := parseNamedFile(t, raw)
	before := string(n.Marshal())
	out := Redacted(n).Marshal()
	text := string(out)
	// body is the file after its XML declaration, which holds a "?".
	_, body, _ := strings.Cut(text, "?>")
	for _, value := range []string{"p4ss", "token=x", "frag", "pwmark", "<password", "attrmark", "attrq", "attrf", "csmark", "clientSecret", "twomark", "@", "?", "#"} {
		if strings.Contains(body, value) {
			t.Errorf("%s is left", value)
		}
	}
	for _, kept := range []string{"<endpoint>https://h.example/p</endpoint>", `href="https://a.example/q"`, "<link></link>",
		"<plain>https://ok.example.com/z</plain>", "<label>Bad</label>", `xmlns="http://soap.sforce.com/2006/04/metadata"`} {
		if !strings.Contains(text, kept) {
			t.Errorf("%s is gone", kept)
		}
	}
	if string(n.Marshal()) != before {
		t.Error("the input was changed")
	}
	if HoldsSecret(out, parseNamedFile(t, text)) {
		t.Error("HoldsSecret counts the redacted form as holding a secret")
	}
	if again := string(Redacted(parseNamedFile(t, text)).Marshal()); again != text {
		t.Error("a second pass changed the file")
	}
	if Redacted(nil) != nil {
		t.Error("nil is not kept")
	}
	// want "any" means "" or a URL without the user name: either is clean.
	for _, c := range []struct{ what, value, want string }{
		{"empty user", "https://@h.example.com/p", "https://h.example.com/p"},
		{"user without password", "https://u@h.example.com/p", "https://h.example.com/p"},
		{"mixed-case scheme", "HtTpS://u:p@h.example.com/p?q=1", "https://h.example.com/p"},
		{"IPv6 host", "https://u:p@[2001:db8::1]:8443/p?q=1", "https://[2001:db8::1]:8443/p"},
		{"encoded @ in user", "https://u%40x:p@h.example.com/p", "https://h.example.com/p"},
		{"spaced and changed", "  https://u:p@h.example.com/p  ", "https://h.example.com/p"},
		{"empty query", "https://h.example.com/p?", "https://h.example.com/p"},
		{"empty fragment", "https://h.example.com/p#", "https://h.example.com/p"},
		{"no secret", " https://h.example.com/p ", " https://h.example.com/p "},
		{"not one URL", "https://h.example.com/%zz", ""},
		{"two URLs", "https://a.example.com/x https://u:p@b.example.com/", ""},
		{"two URLs, no space", "https://a.example.com/x,https://u:p@b.example.com/", ""},
		{"encoded slashes", "https://u@h.example.com/a%2F:%2F%2Fb<", "any"},
	} {
		got := stripURL(c.value)
		clean := !secretURL(got) && stripURL(got) == got && !strings.Contains(got, "u@") && !strings.Contains(got, "u:p")
		if c.want != "any" && got != c.want || !clean {
			t.Errorf("%s: not as expected", c.what)
		}
	}
}

// TestKeptURLRefused: a URL with a user name, a query or a fragment, or a
// text with "://" that is not one URL, in an element or attribute kept in
// the remainder, or in a root attribute, is refused by both parsers with a
// message that names the element or attribute and never the URL. A plain
// URL there is kept.
func TestKeptURLRefused(t *testing.T) {
	t.Parallel()
	named := func(root, more string) string {
		return `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"` + root + `><label>Leg</label><endpoint>https://legacy.example.com</endpoint>` +
			`<principalType>Anonymous</principalType>` + more + `</NamedCredential>`
	}
	external := func(root, more string) string {
		return `<ExternalCredential xmlns="http://soap.sforce.com/2006/04/metadata"` + root + `><label>Ext</label>` +
			`<authenticationProtocol>NoAuthentication</authenticationProtocol>` + more + `</ExternalCredential>`
	}
	parse := func(raw string) error {
		n := parseNamedFile(t, raw)
		if n.Name == "ExternalCredential" {
			_, _, err := ParseExternalCredential("Ext", n)
			return err
		}
		_, _, _, err := ParseNamedCredential("Leg", n)
		return err
	}
	const mark = "keptmark"
	for _, c := range []struct{ what, raw, names string }{
		{"user in text", named("", "<futureLink>https://u:"+mark+"@h.example.com/</futureLink>"), "futureLink"},
		{"query in nested text", named("", "<future><link>https://h.example.com/?k="+mark+"</link></future>"), "link"},
		{"fragment in attribute", named("", `<future href="https://h.example.com/#`+mark+`"/>`), "href"},
		{"not one URL", named("", "<futureLink>a/b https://"+mark+".example.com/</futureLink>"), "futureLink"},
		{"root attribute", named(` ref="https://u:`+mark+`@h.example.com/"`, ""), "ref"},
		{"namespaced attribute", named("", `<future xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:foo="https://h.example.com/?k=`+mark+`"/>`), "foo"},
		{"entity-encoded text", named("", "<futureLink>https:&#47;&#47;u:"+mark+"@h.example.com/</futureLink>"), "futureLink"},
		{"attribute two levels down", named("", `<future><inner><deep href="https://h.example.com/?k=`+mark+`"/></inner></future>`), "href"},
		{"schemaLocation-style pair", named("", `<future xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="ns https://h.example.com/x"/>`), "schemaLocation"},
		{"external text", external("", "<futureLink>https://h.example.com/?k="+mark+"</futureLink>"), "futureLink"},
		{"external root attribute", external(` ref="https://h.example.com/#`+mark+`"`, ""), "ref"},
	} {
		err := parse(c.raw)
		if err == nil {
			t.Errorf("%s: accepted", c.what)
			continue
		}
		if msg := refusalText(err); !strings.Contains(msg, "Invalid "+c.names+":") || strings.Contains(msg, mark) || strings.Contains(msg, "example.com") {
			t.Errorf("%s: the refusal names the wrong thing or quotes the URL", c.what)
		}
	}
	for _, raw := range []string{named("", "<futureLink>https://h.example.com/p</futureLink>"), external(` ref="https://h.example.com/p"`, "<futureLink>https://h.example.com/p</futureLink>")} {
		if err := parse(raw); err != nil {
			t.Errorf("a plain kept URL is refused: %s", refusalText(err))
		}
	}
}
