package callout

import (
	"html"
	"net/http"
	"regexp"
	"sort"

	"salescompel/internal/formula"
)

// credentialValues returns the $Credential values of ld, keyed as
// formula.CredentialRef.Key (D104-33). For a SecuredEndpoint: each
// AuthParameter as <External>.<Name>, then each principal secret under the
// same key, which overrides a parameter whose name differs only in case.
// For a Legacy credential: Username (the column) and Password (the secret).
// The values go only to formula.EvalHeader and to buildBody; Go strings
// can't be cleared, so they live until collected.
func credentialValues(ld *Loaded) map[string]string {
	m := map[string]string{}
	set := func(key, v string) {
		for k := range m {
			if foldEqual(k, key) {
				delete(m, k)
			}
		}
		m[key] = v
	}
	if ld.Named.Kind == kindLegacy {
		set(secretUsername, ld.Named.Username)
		if v, ok := ld.secret(secretPassword); ok {
			set(secretPassword, string(v))
		}
		return m
	}
	if ld.External == nil {
		return m
	}
	ec := ld.External.Name
	for _, p := range ld.params(paramAuthParameter) {
		set(ec+"."+p.Name, p.Value)
	}
	for _, s := range ld.Secrets {
		set(ec+"."+s.Name, string(s.Value))
	}
	return m
}

// lookupFold returns the value whose key equals key in any ASCII case.
func lookupFold(values map[string]string, key string) string {
	if v, ok := values[key]; ok {
		return v
	}
	for k, v := range values {
		if foldEqual(k, key) {
			return v
		}
	}
	return ""
}

// mergeField finds a $Credential merge field in a caller's header value or
// body: {! then optional white space then $Credential, in any ASCII case.
var mergeField = regexp.MustCompile(`(?i)\{!\s*\$credential`)

// bodyMergeField is a simple $Credential merge field of a body:
// {!$Credential.Username}, {!$Credential.Password} or
// {!$Credential.<External>.<Name>}.
var bodyMergeField = regexp.MustCompile(`(?i)\{!\s*\$credential\.([A-Za-z0-9_]+)(?:\.([A-Za-z0-9_]+))?\s*\}`)

// refusedHeaders may not be set by a credential or a caller (D104-33): they
// would change the framing of the request or where it goes. Any Proxy-*
// header is refused as well.
var refusedHeaders = map[string]bool{
	"host": true, "content-length": true, "transfer-encoding": true,
	"connection": true, "te": true, "upgrade": true,
}

// headerNameAllowed reports whether name is an HTTP token (RFC 9110 5.6.2)
// that no rule refuses. With generation on, Authorization is the runtime's
// alone (D104-34).
func headerNameAllowed(name string, generate bool) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			continue
		}
		switch c {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		}
		return false
	}
	lower := foldKey(name)
	if refusedHeaders[lower] || len(lower) >= 6 && lower[:6] == "proxy-" {
		return false
	}
	return !(generate && lower == "authorization")
}

// headerValueAllowed refuses CR, LF, NUL and every other control character
// but horizontal tab.
func headerValueAllowed(v string) bool {
	for i := 0; i < len(v); i++ {
		if c := v[i]; (c < 0x20 && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

// evalHeader checks a header formula again (the stored text may predate a
// rule) and evaluates it in Go (D104-12).
func evalHeader(raw string, values map[string]string) (string, bool) {
	h, problems := formula.CheckHeader(raw)
	if len(problems) > 0 || h == nil {
		return "", false
	}
	v, err := formula.EvalHeader(h, values)
	if err != nil {
		return "", false
	}
	return v, true
}

// buildHeaders builds the request header: the Named Credential's headers by
// sequence, then a Custom External Credential's AuthHeaders by sequence, of
// which one named like a Named Credential header is dropped, then the
// caller's, of which one named like a credential header is dropped
// (assumed: the credential's header wins). Every name and every evaluated
// value is checked. A caller's value may use $Credential merge fields only
// with allowMergeFieldsInHeader. With verbatim the caller's values are sent
// as they are: never expanded and never refused for a merge field, whatever
// that flag says; the name and value checks still apply.
func buildHeaders(ld *Loaded, caller http.Header, values map[string]string, verbatim bool) (http.Header, bool) {
	generate := ld.Named.GenerateAuthorizationHeader
	out := http.Header{}
	taken := map[string]bool{}
	add := func(name, raw string) bool {
		if !headerNameAllowed(name, generate) {
			return false
		}
		v, ok := evalHeader(raw, values)
		if !ok || !headerValueAllowed(v) {
			return false
		}
		out.Add(name, v)
		taken[foldKey(name)] = true
		return true
	}
	named := append([]Header(nil), ld.Named.Headers...)
	sort.SliceStable(named, func(i, j int) bool { return named[i].Sequence < named[j].Sequence })
	for _, h := range named {
		if !add(h.Name, h.Value) {
			return nil, false
		}
	}
	if ld.Named.Kind == kindSecured && ld.External != nil && ld.External.Protocol == protoCustom {
		fromNamed := make(map[string]bool, len(taken))
		for k := range taken {
			fromNamed[k] = true
		}
		auth := ld.params(paramAuthHeader)
		sort.SliceStable(auth, func(i, j int) bool { return auth[i].Sequence < auth[j].Sequence })
		for _, p := range auth {
			if fromNamed[foldKey(p.Name)] {
				continue
			}
			if !add(p.Name, p.Value) {
				return nil, false
			}
		}
	}
	for name, list := range caller {
		if !headerNameAllowed(name, generate) {
			return nil, false
		}
		vals := make([]string, 0, len(list))
		for _, raw := range list {
			if !headerValueAllowed(raw) {
				return nil, false
			}
			v := raw
			switch {
			case verbatim:
				// Sent as given (spec "Request", Verbatim).
			case ld.Named.AllowMergeFieldsInHeader:
				var ok bool
				if v, ok = evalHeader(raw, values); !ok || !headerValueAllowed(v) {
					return nil, false
				}
			case mergeField.MatchString(raw):
				return nil, false
			}
			vals = append(vals, v)
		}
		if taken[foldKey(name)] {
			continue
		}
		for _, v := range vals {
			out.Add(name, v)
		}
	}
	return out, true
}

// buildBody returns the body to send. Without allowMergeFieldsInBody a body
// holding a $Credential merge field is refused. With it, the simple forms
// are replaced by their values HTML-encoded (D104-33): Username and Password
// for a Legacy credential, <External>.<Name> of this credential's External
// Credential for a SecuredEndpoint. Any other text is left as it is; a body
// is never read as a formula. With verbatim the body is sent as it is,
// whatever allowMergeFieldsInBody says.
func buildBody(ld *Loaded, body []byte, values map[string]string, verbatim bool) ([]byte, bool) {
	if body == nil || verbatim {
		return body, true
	}
	if !ld.Named.AllowMergeFieldsInBody {
		if mergeField.Match(body) {
			return nil, false
		}
		return body, true
	}
	legacy := ld.Named.Kind == kindLegacy
	return bodyMergeField.ReplaceAllFunc(body, func(m []byte) []byte {
		sub := bodyMergeField.FindSubmatch(m)
		first, second := string(sub[1]), string(sub[2])
		var key string
		switch {
		case legacy && second == "" && (foldEqual(first, secretUsername) || foldEqual(first, secretPassword)):
			key = first
		case !legacy && second != "" && ld.External != nil && foldEqual(first, ld.External.Name):
			key = ld.External.Name + "." + second
		default:
			return m
		}
		return []byte(html.EscapeString(lookupFold(values, key)))
	}), true
}
