package formula

import "strings"

// $Credential reads a named credential's authentication parameters. Only a
// header formula of a Named or External Credential may use it (CheckHeader):
// its values are secrets, so a formula that compiles to SQL must never see
// one, not even as a bind parameter.
const credentialOutsideHeader = "Global $Credential is only available in named credential header formulas"

func isCredentialRoot(name string) bool { return strings.EqualFold(name, "Credential") }

// blobResultProblem refuses a formula whose result type is Blob: no field,
// rule, default or flow can store or return binary data.
func blobResultProblem() Problem {
	return Problem{Code: CodeReturnType, Message: "Formula result is data type (Blob), which can't be stored or returned", Pos: Pos{1, 1}}
}

// CredentialRef is one $Credential merge field of a header value. Credential
// is the External Credential's name and Name its parameter, as written. The
// legacy $Credential.Username and $Credential.Password have no Credential.
type CredentialRef struct {
	Credential, Name string
}

// Legacy reports whether r is $Credential.Username or $Credential.Password.
func (r CredentialRef) Legacy() bool { return r.Credential == "" }

// Key is r's key in the values EvalHeader reads: "<Credential>.<Name>", or
// "Username" and "Password" for the legacy fields.
func (r CredentialRef) Key() string {
	if r.Legacy() {
		return r.Name
	}
	return r.Credential + "." + r.Name
}

// credentialRef reads a $Credential global of a header formula.
func credentialRef(x *Global) (CredentialRef, *Problem) {
	switch {
	case len(x.Parts) == 3:
		return CredentialRef{Credential: x.Parts[1], Name: x.Parts[2]}, nil
	case len(x.Parts) == 2 && strings.EqualFold(x.Parts[1], "Username"):
		return CredentialRef{Name: "Username"}, nil
	case len(x.Parts) == 2 && strings.EqualFold(x.Parts[1], "Password"):
		return CredentialRef{Name: "Password"}, nil
	}
	return CredentialRef{}, &Problem{Code: CodeUnsupportedFunction, Pos: x.Pos(),
		Message: "Global $" + strings.Join(x.Parts, ".") + " is not supported in header formulas"}
}

// lookupCredential finds r's value: the key as written first, then one that
// differs only in ASCII case. The lexer reads only ASCII names, and ASCII
// folding matches the tables' lower(name COLLATE "C") uniqueness. A missing
// value reads as empty text.
func lookupCredential(values map[string]string, r CredentialRef) string {
	key := r.Key()
	if v, ok := values[key]; ok {
		return v
	}
	upper := upperIdentifier(key)
	var found string
	var foundKey string
	for k, v := range values {
		// The smallest matching key wins, so the result doesn't depend on map order.
		if upperIdentifier(k) == upper && (foundKey == "" || k < foundKey) {
			found, foundKey = v, k
		}
	}
	return found
}
