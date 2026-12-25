package formula

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
)

// EvalHeader takes no Querier, transaction or pool: a credential value never
// reaches SQL (D104-12).
var _ func(*HeaderValue, map[string]string) (string, error) = EvalHeader

func header(t *testing.T, src string, values map[string]string) string {
	t.Helper()
	h, p := CheckHeader(src)
	if p != nil {
		t.Fatalf("CheckHeader(%q): %v", src, p)
	}
	v, err := EvalHeader(h, values)
	if err != nil {
		t.Fatalf("EvalHeader(%q): %v", src, err)
	}
	return v
}

func TestHeaderFormulas(t *testing.T) {
	t.Parallel()
	values := map[string]string{"X.User": "ann", "X.Pass": "s3cr:et", "X.Token": "tok", "Username": "lu", "Password": "lp"}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("ann:s3cr:et"))
	for _, tc := range [][2]string{
		{"{!BASE64ENCODE(BLOB($Credential.X.User & ':' & $Credential.X.Pass))}", basic[len("Basic "):]},
		{"{!'Basic ' & BASE64ENCODE(BLOB($Credential.X.User & ':' & $Credential.X.Pass))}", basic},
		{"{!$Credential.X.Token}", "tok"},
		{"Bearer {!$Credential.X.Token}", "Bearer tok"},
		{"Bearer {! $credential.x.token }", "Bearer tok"}, // names match in any ASCII case
		{"{!$Credential.X.Token}-{!$Credential.X.User}!", "tok-ann!"},
		{"plain text, no formula", "plain text, no formula"},
		{"", ""},
		{"a } b", "a } b"},
		{"{!$Credential.X.Missing}", ""},
		{"[{!$Credential.Other.Token}]", "[]"},
		{"{!'}' & $Credential.X.Token /* } */}", "}tok"},
		{`{!"\"}" & 'x'}`, `"}x`},
		{"{!$Credential.Username}:{!$Credential.Password}", "lu:lp"},
		{"{!$Credential.username}", "lu"},
		{"{!BASE64ENCODE(BLOB(''))}", ""},
		{"{!BASE64ENCODE(BLOB('é'))}", base64.StdEncoding.EncodeToString([]byte("é"))},
	} {
		if got := header(t, tc[0], values); got != tc[1] {
			t.Errorf("%q = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestHeaderRefs(t *testing.T) {
	t.Parallel()
	h, p := CheckHeader("{!$Credential.X.User & $Credential.x.user & $Credential.Y.Token}{!$Credential.Password}")
	if p != nil {
		t.Fatal(p)
	}
	want := []CredentialRef{{"X", "User"}, {"Y", "Token"}, {"", "Password"}}
	if got := h.Refs(); !slices.Equal(got, want) {
		t.Fatalf("Refs = %v, want %v", got, want)
	}
	if !want[2].Legacy() || want[0].Legacy() || want[0].Key() != "X.User" || want[2].Key() != "Password" {
		t.Fatal("Legacy or Key")
	}
}

func TestFormulaHeaderRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		src, code, msg string
		pos            Pos
	}{
		{"{!$Credential.X.Token", CodeSyntax, "Syntax error. Missing '}'", Pos{1, 1}},
		{"Bearer {!'abc}", CodeSyntax, "Syntax error. Missing '}'", Pos{1, 8}},
		{"a{!}", CodeSyntax, "", Pos{1, 4}},
		{"{!IF(true, 'a', 'b')}", CodeUnsupportedFunction, "Function IF is not supported in header formulas", Pos{1, 3}},
		{"{!HMAC('SHA256', BLOB('a'), BLOB('b'))}", CodeUnsupportedFunction, "Function HMAC is not supported in header formulas", Pos{1, 3}},
		{"x {!NOSUCH('a')}", CodeUnsupportedFunction, "Function NOSUCH is not supported in header formulas", Pos{1, 5}},
		{"{!'a' + 'b'}", CodeUnsupportedFunction, "Operator + is not supported in header formulas", Pos{1, 7}},
		{"{!1}", CodeUnsupportedFunction, "Only text, &, $Credential, BLOB and BASE64ENCODE are supported in header formulas", Pos{1, 3}},
		{"{!true}", CodeUnsupportedFunction, "Only text, &, $Credential, BLOB and BASE64ENCODE are supported in header formulas", Pos{1, 3}},
		{"{!Name}", CodeUnsupportedFunction, "Field Name is not available in header formulas", Pos{1, 3}},
		{"{!$User.Id}", CodeUnsupportedFunction, "Global $User is not available in header formulas", Pos{1, 3}},
		{"{!$Credential.OAuthToken}", CodeUnsupportedFunction, "Global $Credential.OAuthToken is not supported in header formulas", Pos{1, 3}},
		{"{!$Credential.X.Y.Z}", CodeUnsupportedFunction, "Global $Credential.X.Y.Z is not supported in header formulas", Pos{1, 3}},
		{"{!BLOB('a')}", CodeReturnType, "Formula result is data type (Blob), incompatible with expected data type (Text).", Pos{1, 3}},
		{"{!BLOB('a') & 'b'}", CodeWrongArgType, "Incorrect parameter type for operator '&'. Expected Text, received Blob", Pos{1, 13}},
		{"{!BASE64ENCODE('a')}", CodeWrongArgType, "Incorrect parameter type for function 'BASE64ENCODE()'. Expected Blob, received Text", Pos{1, 16}},
		{"{!BLOB(BLOB('a'))}", CodeWrongArgType, "Incorrect parameter type for function 'BLOB()'. Expected Text, received Blob", Pos{1, 8}},
		{"{!BLOB()}", CodeWrongArgCount, "Incorrect number of parameters for function 'BLOB()'. Expected 1, received 0", Pos{1, 3}},
		{"ok\n  {!-'a'}", CodeUnsupportedFunction, "Operator - is not supported in header formulas", Pos{2, 5}},
	} {
		h, p := CheckHeader(tc.src)
		if h != nil || len(p) != 1 || p[0].Code != tc.code || (tc.msg != "" && p[0].Message != tc.msg) || p[0].Pos != tc.pos {
			t.Errorf("CheckHeader(%q) = %v, %v; want %s %q at %v", tc.src, h, p, tc.code, tc.msg, tc.pos)
		}
	}
}

func TestFormulaHeaderTooLarge(t *testing.T) {
	t.Parallel()
	// Each BASE64ENCODE grows its input by a third; 30 nested calls (the
	// parser allows about 31) would otherwise make about 5 MB.
	src := "{!" + strings.Repeat("BASE64ENCODE(BLOB(", 30) + "$Credential.X.Y" + strings.Repeat("))", 30) + "}"
	h, p := CheckHeader(src)
	if p != nil {
		t.Fatal(p)
	}
	secret := strings.Repeat("s", 1000)
	_, err := EvalHeader(h, map[string]string{"X.Y": secret})
	if !errors.Is(err, ErrHeaderTooLarge) || strings.Contains(err.Error(), "sss") {
		t.Fatalf("err = %v", err)
	}
	long := strings.Repeat("a", maxHeaderBytes)
	if _, err := EvalHeader(header0(t, "a{!$Credential.X.Y}"), map[string]string{"X.Y": long}); !errors.Is(err, ErrHeaderTooLarge) {
		t.Fatalf("value over the cap: %v", err)
	}
	if v, err := EvalHeader(header0(t, long), nil); err != nil || v != long {
		t.Fatalf("at the cap: %v", err)
	}
	if _, p := CheckHeader(long + "a"); len(p) != 1 || p[0].Code != CodeTooLong || strings.Contains(p[0].Message, "aaa") {
		t.Fatalf("source over the cap: %v", p)
	}
	// A long & chain after a large value copies each part once and stays
	// under the cap.
	chain := "{!" + strings.Repeat("BASE64ENCODE(BLOB(", 10) + "$Credential.X.Y" + strings.Repeat("))", 10) + strings.Repeat("&''", 1900) + "}"
	if v, err := EvalHeader(header0(t, chain), map[string]string{"X.Y": "s"}); err != nil || v == "" {
		t.Fatalf("chain: %v", err)
	}
	many := strings.Repeat("'a'&", maxHeaderNodes) + "'a'"
	if _, p := CheckHeader("{!" + many + "}"); len(p) != 1 || p[0].Code != CodeTooComplex {
		t.Fatalf("nodes: %v", p)
	}
}

func header0(t *testing.T, src string) *HeaderValue {
	t.Helper()
	h, p := CheckHeader(src)
	if p != nil {
		t.Fatal(p)
	}
	return h
}

// $Credential, BLOB, BASE64ENCODE and a Blob result stay refused in every
// formula that compiles to SQL.
func TestCredentialOutsideHeaders(t *testing.T) {
	t.Parallel()
	for _, ctx := range []Context{ContextField, ContextValidation, ContextDefault} {
		for _, src := range []string{"$Credential.X.Token", "$credential.Username", "'a' & $Credential.X.Y"} {
			p := Check(standardSnapshot(), "Account", src, Options{Type: TText, Context: ctx})
			if len(p) != 1 || p[0].Code != CodeUnsupportedFunction || p[0].Message != credentialOutsideHeader {
				t.Errorf("%s in %d: %v", src, ctx, p)
			}
		}
		// Not in the shared function table (funcs.go is unchanged), so the
		// refusal is the one any unknown function gets.
		for _, name := range []string{"BASE64ENCODE", "BLOB"} {
			p := Check(standardSnapshot(), "Account", name+"('a')", Options{Type: TAny, Context: ctx})
			if len(p) != 1 || p[0].Code != CodeUnknownFunction || p[0].Message != "Unknown function "+name+". Check spelling." {
				t.Errorf("%s in %d: %v", name, ctx, p)
			}
		}
		p := Check(standardSnapshot(), "Account", "'a'", Options{Type: TBlob, Context: ctx})
		if len(p) != 1 || p[0].Code != CodeReturnType || !strings.Contains(p[0].Message, "Blob") {
			t.Errorf("Blob result in %d: %v", ctx, p)
		}
	}
	for _, src := range []string{"{!$Credential.X.Y}", "{!$Credential.Username}"} {
		// Refused even where the flow has a resource of that name.
		params := map[string]Type{"$credential.x.y": TText, "$credential.username": TText}
		p := Check(standardSnapshot(), "", src, Options{Type: TText, Context: ContextFlow, Params: params})
		if len(p) != 1 || p[0].Code != CodeUnsupportedFunction || p[0].Message != credentialOutsideHeader {
			t.Errorf("%s in a flow: %v", src, p)
		}
	}
	for _, src := range []string{"$Credential.X.Y", "BLOB('a')", "BASE64ENCODE(BLOB('a'))"} {
		if p := Check(standardSnapshot(), "", src, Options{Type: TAny, Context: ContextFlow}); len(p) != 1 {
			t.Errorf("%s in a flow: %v", src, p)
		}
	}
	p := Check(standardSnapshot(), "", "'a'", Options{Type: TBlob, Context: ContextFlow})
	if len(p) != 1 || p[0].Code != CodeReturnType {
		t.Errorf("Blob flow result: %v", p)
	}
	if _, ok := functions["BLOB"]; ok {
		t.Error("BLOB is in the shared function table")
	}
	if _, ok := functions["BASE64ENCODE"]; ok {
		t.Error("BASE64ENCODE is in the shared function table")
	}
}
