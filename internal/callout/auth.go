package callout

import "encoding/base64"

// Secret names the runtime reads (assumed: the documented principal
// parameters of each protocol, as Setup and deploy store them; a legacy
// credential's password is stored as Password by credentials.Parse). Names
// match in any ASCII case.
const (
	secretUsername     = "Username"
	secretPassword     = "Password"
	secretClientID     = "ClientId"
	secretClientSecret = "ClientSecret"
)

// authorize sets the Authorization header that the credential generates
// when generateAuthorizationHeader is on (D104-34): Basic for a Basic
// principal and for a legacy Password credential, and a bearer token for
// Oauth, which Do fetches. NoAuthentication and Custom generate none. With
// the flag off nothing is generated.
func authorize(ld *Loaded, p *prepared) *Error {
	nc := &ld.Named
	if !nc.GenerateAuthorizationHeader {
		return nil
	}
	switch {
	case nc.Kind == kindSecured && ld.External.Protocol == protoBasic:
		user, okUser := ld.secret(secretUsername)
		pass, okPass := ld.secret(secretPassword)
		if !okUser || !okPass {
			return &Error{Kind: KindConfig}
		}
		return setBasic(p, user, pass)
	case nc.Kind == kindLegacy && nc.Protocol == protoPassword:
		pass, ok := ld.secret(secretPassword)
		if !ok {
			return &Error{Kind: KindConfig}
		}
		return setBasic(p, []byte(nc.Username), pass)
	case nc.Kind == kindSecured && ld.External.Protocol == protoOauth:
		p.oauth = true
	}
	return nil
}

// setBasic sets Authorization: Basic base64(user:pass) (RFC 7617). A user
// name holding a colon or a control character is refused: it would change
// where the password starts.
func setBasic(p *prepared, user, pass []byte) *Error {
	if len(user) == 0 {
		return &Error{Kind: KindConfig}
	}
	for _, c := range user {
		if c == ':' || c < 0x20 || c == 0x7f {
			return &Error{Kind: KindConfig}
		}
	}
	plain := make([]byte, 0, len(user)+1+len(pass))
	plain = append(append(append(plain, user...), ':'), pass...)
	value := "Basic " + base64.StdEncoding.EncodeToString(plain)
	clear(plain)
	p.header.Set("Authorization", value)
	return nil
}
