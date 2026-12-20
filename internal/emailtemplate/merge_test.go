package emailtemplate

import (
	"html"
	"reflect"
	"strings"
	"testing"
)

func TestMergeTokens(t *testing.T) {
	cases := []struct {
		name, in string
		want     []Token
	}{
		{"object and field", "Hi {!Contact.FirstName}!",
			[]Token{{Object: "Contact", Field: "FirstName", Start: 3, End: 23}}},
		{"case kept", "{!contact.firstname}",
			[]Token{{Object: "contact", Field: "firstname", Start: 0, End: 20}}},
		{"spaces and default", "{! Contact.FirstName , Friend }",
			[]Token{{Object: "Contact", Field: "FirstName", Default: "Friend", Start: 0, End: 31}}},
		{"spaces around the dot", "{!Contact . FirstName}",
			[]Token{{Object: "Contact", Field: "FirstName", Start: 0, End: 22}}},
		{"default keeps later commas", "{!Lead.Company, A, B}",
			[]Token{{Object: "Lead", Field: "Company", Default: "A, B", Start: 0, End: 21}}},
		{"two hops", "{!Contact.Account.Name}",
			[]Token{{Object: "Contact", Field: "", Start: 0, End: 23}}},
		{"no dot", "{!Today}",
			[]Token{{Object: "Today", Start: 0, End: 8}}},
		{"no closing brace", "Hi {!Contact.FirstName", nil},
		{"closing brace missing after a token", "{!A.B} and {!C.D",
			[]Token{{Object: "A", Field: "B", Start: 0, End: 6}}},
		{"lightning", "Hi {{{Recipient.FirstName}}}", nil},
		{"plain braces", "{not a field} {}", nil},
		{"adjacent", "{!Contact.FirstName}{!Contact.LastName}",
			[]Token{
				{Object: "Contact", Field: "FirstName", Start: 0, End: 20},
				{Object: "Contact", Field: "LastName", Start: 20, End: 39},
			}},
		{"empty", "{!}", []Token{{Start: 0, End: 3}}},
		{"multibyte text before", "Grüße {!User.FirstName}",
			[]Token{{Object: "User", Field: "FirstName", Start: 8, End: 25}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Tokens(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Tokens(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
			for _, tok := range got {
				if s := tc.in[tok.Start:tok.End]; !strings.HasPrefix(s, "{!") || !strings.HasSuffix(s, "}") {
					t.Fatalf("token span %q is not a merge field", s)
				}
			}
		})
	}
}

func TestMergeDefaults(t *testing.T) {
	values := map[string]string{"Contact.FirstName": "Ada", "Account.Name": ""}
	value := func(tok Token) string { return values[tok.Object+"."+tok.Field] }
	cases := []struct{ in, want string }{
		{"{!Contact.FirstName, there}", "Ada"},
		{"{!Account.Name, your company}", "your company"},
		{"[{!Account.Name}]", "[]"},
		{"[{!Lead.Company,}]", "[]"},
		{"no fields here", "no fields here"},
		{"Hi {!Contact.FirstName", "Hi {!Contact.FirstName"},
	}
	for _, tc := range cases {
		if got := Merge(tc.in, value, nil); got != tc.want {
			t.Errorf("Merge(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := Merge("{!A.B, fallback}", nil, nil); got != "fallback" {
		t.Errorf("nil value func: got %q", got)
	}

	body := Merge(string(readTestdata(t, "Text.email")), value, nil)
	for _, want := range []string{"Hello Ada,", "numbers for  by the end", "Kind regards,\n\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("merged Text.email lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "{!") {
		t.Errorf("merged Text.email still holds a merge field:\n%s", body)
	}
}

func TestMergeSinglePass(t *testing.T) {
	value := func(tok Token) string {
		switch tok.Field {
		case "Description":
			return "{!User.Email}"
		case "Email":
			return "sender@example.invalid"
		}
		return ""
	}
	got := Merge("Note: {!Contact.Description} / {!Contact.Title, {!User.Email}", value, html.EscapeString)
	// The second field ends at the first "}", so its default is "{!User.Email" as written.
	want := "Note: {!User.Email} / {!User.Email"
	if got != want {
		t.Fatalf("Merge = %q, want %q", got, want)
	}
	calls := 0
	Merge("{!A.B}{!C.D}", func(Token) string { calls++; return "{!E.F}" }, nil)
	if calls != 2 {
		t.Fatalf("value called %d times, want 2", calls)
	}
}

func TestMergeEscapes(t *testing.T) {
	value := func(tok Token) string {
		switch tok.Field {
		case "Description":
			return `<script>alert("x")</script> & more`
		case "FirstName":
			return "Ada"
		}
		return ""
	}
	got := Merge(string(readTestdata(t, "Html.email")), value, html.EscapeString)
	if strings.Contains(got, "<script>") {
		t.Fatalf("unescaped script in merged HTML:\n%s", got)
	}
	if !strings.Contains(got, "&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; &amp; more") {
		t.Fatalf("escaped value missing from merged HTML:\n%s", got)
	}
	if !strings.Contains(got, "<p>Dear Ada,</p>") || !strings.Contains(got, "<em>") {
		t.Fatalf("template markup changed:\n%s", got)
	}
	if got := Merge("{!Account.Name, A & B}", func(Token) string { return "" }, html.EscapeString); got != "A &amp; B" {
		t.Fatalf("default not escaped: %q", got)
	}

	for _, in := range []string{"a\r\nBcc: x", "a\rB", "a\nB", "\r\n\r\n", "a\n\rb"} {
		out := SubjectSafe(in)
		if strings.ContainsAny(out, "\r\n") {
			t.Errorf("SubjectSafe(%q) = %q holds CR or LF", in, out)
		}
	}
	if got := SubjectSafe("a\r\nBcc: x"); got != "a Bcc: x" {
		t.Errorf("SubjectSafe CRLF = %q, want one space", got)
	}
	subject := Merge("Re: {!Contact.Title}", func(Token) string { return "x\r\nBcc: y@example.invalid" }, SubjectSafe)
	if strings.ContainsAny(subject, "\r\n") {
		t.Errorf("merged subject holds CR or LF: %q", subject)
	}
}

func FuzzMergeTokens(f *testing.F) {
	for _, seed := range []string{
		"", "{!", "}", "{!}", "{!A.B}", "{! a . b , c }", "{!A.B.C}", "{!A.B", "{{{Recipient.FirstName}}}",
		"{!A}{!B}", "{!{!A}}", "x{!a,}y", "Grüße {!User.FirstName}", "{!\xff.\xfe}",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		prev := 0
		for _, tok := range Tokens(s) {
			if tok.Start < prev || tok.Start >= tok.End || tok.End > len(s) {
				t.Fatalf("Tokens(%q): bad span %d..%d after %d", s, tok.Start, tok.End, prev)
			}
			if span := s[tok.Start:tok.End]; !strings.HasPrefix(span, "{!") || !strings.HasSuffix(span, "}") {
				t.Fatalf("Tokens(%q): span %q is not a merge field", s, span)
			}
			prev = tok.End
		}
		Merge(s, func(tok Token) string { return tok.Object + "{!" + tok.Field + "}" }, html.EscapeString)
		if out := SubjectSafe(s); strings.ContainsAny(out, "\r\n") {
			t.Fatalf("SubjectSafe(%q) = %q", s, out)
		}
	})
}

func TestMergeHTMLDefaultIsAuthoredHTML(t *testing.T) {
	blank := func(Token) string { return "" }
	for in, want := range map[string]string{
		"{!Contact.FirstName, Friends &amp; Family}": "Friends &amp; Family",
		"{!Contact.FirstName, A & B}":                "A &amp; B",
		"{!Contact.FirstName, &lt;b&gt;}":            "&lt;b&gt;",
	} {
		if got := MergeHTML(in, blank); got != want {
			t.Errorf("MergeHTML(%q) = %q, want %q", in, got, want)
		}
	}
	if got := MergeHTML("<p>{!Contact.FirstName, x}</p>", func(Token) string { return "<b>&amp;</b>" }); got != "<p>&lt;b&gt;&amp;amp;&lt;/b&gt;</p>" {
		t.Errorf("value: got %q, want it escaped as written", got)
	}
}
