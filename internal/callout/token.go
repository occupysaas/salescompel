package callout

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// tokenResponseLimit caps a token response (spec "Callout runtime" 4);
	// Exchange reads no more than this many bytes plus one.
	tokenResponseLimit = 1 << 20
	// tokenEarly is how long before expires_in a cached token is dropped.
	tokenEarly = 30 * time.Second
	// maxCachedTokens bounds the cache; past it the cache starts empty.
	maxCachedTokens = 10000
	// maxTokenLife bounds expires_in so that it can't overflow a Duration.
	maxTokenLife = 365 * 24 * time.Hour
)

// tokenKey names one cached token: the tenant, the Named Credential, the
// External Credential and the principal row ids (D104-03). The Named
// Credential's id keeps two Named Credentials over one External Credential
// from replacing each other's entry when their revisions differ.
type tokenKey struct{ tenant, named, external, principal string }

// tokenEntry is a cached token. stamp holds the revisions and the secret
// rows read when it was fetched; a lookup with another stamp drops it.
// expires is zero when the response gave no expires_in.
type tokenEntry struct {
	stamp, token string
	expires      time.Time
}

func tokenKeyOf(tenant string, ld *Loaded) tokenKey {
	return tokenKey{tenant: tenant, named: ld.Named.ID, external: ld.External.ID, principal: ld.Principal.ID}
}

// tokenStamp is the Named and External Credential revisions and the sorted
// (id, changed_at) of every secret row read (D104-03), so a token fetched
// before a secret changed is never used after it.
func tokenStamp(ld *Loaded) string {
	rows := make([]string, len(ld.Secrets))
	for i, s := range ld.Secrets {
		rows[i] = s.ID + "@" + strconv.FormatInt(s.ChangedAt.UnixNano(), 10)
	}
	sort.Strings(rows)
	return strconv.FormatInt(ld.Named.Revision, 10) + "/" + strconv.FormatInt(ld.External.Revision, 10) + "/" + strings.Join(rows, ",")
}

// refreshStatus reports whether status asks for a new token: 401, or a
// status an AdditionalRefreshStatusCode parameter lists.
func refreshStatus(ld *Loaded, status int) bool {
	if status == http.StatusUnauthorized {
		return true
	}
	for _, p := range ld.params(paramRefreshStatus) {
		if n, err := strconv.Atoi(strings.TrimSpace(p.Value)); err == nil && n == status {
			return true
		}
	}
	return false
}

// token returns a cached token for key whose stamp matches and which has
// not expired, or fetches one. fresh skips the cache.
func (r *Runtime) token(ctx context.Context, ld *Loaded, tenant, name, method string, key tokenKey, stamp string,
	deadline time.Time, budget *Budget, fresh bool) (string, error) {
	if !fresh {
		now := r.now()
		r.mu.Lock()
		e, ok := r.tokens[key]
		if ok && e.stamp == stamp && (e.expires.IsZero() || now.Before(e.expires)) {
			r.mu.Unlock()
			return e.token, nil
		}
		if ok {
			delete(r.tokens, key)
		}
		r.mu.Unlock()
	}
	token, life, hasLife, err := r.fetchToken(ctx, ld, tenant, name, method, deadline, budget)
	if err != nil {
		return "", err
	}
	entry := tokenEntry{stamp: stamp, token: token}
	if hasLife {
		// fetchToken returns a life of zero for an expires_in that is NaN,
		// not positive or within tokenEarly, and clamps a large one to
		// maxTokenLife, so this subtraction can't overflow.
		life -= tokenEarly
		if life <= 0 {
			// Good for this callout only: not cached.
			return token, nil
		}
		entry.expires = r.now().Add(life)
	}
	r.mu.Lock()
	if r.tokens == nil || len(r.tokens) >= maxCachedTokens {
		r.tokens = map[tokenKey]tokenEntry{}
	}
	r.tokens[key] = entry
	r.mu.Unlock()
	return token, nil
}

// dropToken removes key's entry if it still holds token.
func (r *Runtime) dropToken(key tokenKey, token string) {
	r.mu.Lock()
	if e, ok := r.tokens[key]; ok && e.token == token {
		delete(r.tokens, key)
	}
	r.mu.Unlock()
}

// fetchToken runs the client-credentials grant (RFC 6749 4.4) against the
// AuthProviderUrl through the guarded client, with the callout's deadline
// and budget. The variant ClientCredentialsClientSecret sends the client id
// and secret in the body, ClientCredentialsClientSecretBasic as HTTP Basic
// (RFC 6749 2.3.1). A failure is KindToken with the status, never the body;
// a callout limit or deadline keeps its own kind.
func (r *Runtime) fetchToken(ctx context.Context, ld *Loaded, tenant, name, method string, deadline time.Time,
	budget *Budget) (string, time.Duration, bool, error) {
	fail := func(kind string, status int) (string, time.Duration, bool, error) {
		return "", 0, false, &Error{Credential: name, Method: method, Status: status, Kind: kind}
	}
	urls, variants := ld.params(paramProviderURL), ld.params(paramVariant)
	id, okID := ld.secret(secretClientID)
	secret, okSecret := ld.secret(secretClientSecret)
	if len(urls) != 1 || len(variants) != 1 || !okID || !okSecret || len(id) == 0 {
		return fail(KindConfig, 0)
	}
	target, err := url.Parse(urls[0].Value)
	if err != nil || target.User != nil || target.Host == "" || target.Fragment != "" || strings.Contains(urls[0].Value, "#") {
		return fail(KindConfig, 0)
	}
	form := url.Values{"grant_type": {"client_credentials"}}
	header := http.Header{}
	header.Set("Content-Type", "application/x-www-form-urlencoded")
	header.Set("Accept", "application/json")
	switch {
	case foldEqual(variants[0].Value, "ClientCredentialsClientSecret"):
		form.Set("client_id", string(id))
		form.Set("client_secret", string(secret))
	case foldEqual(variants[0].Value, "ClientCredentialsClientSecretBasic"):
		pair := url.QueryEscape(string(id)) + ":" + url.QueryEscape(string(secret))
		header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(pair)))
	default:
		return fail(KindConfig, 0)
	}
	remaining := deadline.Sub(r.now())
	if remaining <= 0 || remaining < r.Client.Limits.MinTimeout {
		return fail(KindTimeout, 0)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return fail(KindConfig, 0)
	}
	req.Header = header
	resp, err := r.Client.Exchange(ctx, Outbound{Tenant: tenant, Credential: name, Request: req, Timeout: remaining,
		Budget: budget, MaxResponseBytes: tokenResponseLimit})
	if err != nil {
		var ce *Error
		if errors.As(err, &ce) {
			if ce.Kind == KindLimit || ce.Kind == KindTimeout {
				return fail(ce.Kind, ce.Status)
			}
			return fail(KindToken, ce.Status)
		}
		return fail(KindToken, 0)
	}
	defer func() {
		clear(resp.Body)
		resp.Release()
	}()
	if len(resp.Body) > tokenResponseLimit || resp.Status != http.StatusOK {
		return fail(KindToken, resp.Status)
	}
	var answer struct {
		AccessToken string          `json:"access_token"`
		TokenType   *string         `json:"token_type"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
	}
	if json.Unmarshal(resp.Body, &answer) != nil || !validToken(answer.AccessToken) ||
		(answer.TokenType != nil && !foldEqual(*answer.TokenType, "Bearer")) {
		return fail(KindToken, resp.Status)
	}
	if len(answer.ExpiresIn) == 0 || string(answer.ExpiresIn) == "null" {
		return answer.AccessToken, 0, false, nil
	}
	var seconds float64
	if json.Unmarshal(answer.ExpiresIn, &seconds) != nil {
		return fail(KindToken, resp.Status)
	}
	// NaN, zero, a negative or a value within tokenEarly: good for this
	// callout only. Checked before the conversion, which would overflow.
	if !(seconds > tokenEarly.Seconds()) {
		return answer.AccessToken, 0, true, nil
	}
	life := maxTokenLife
	if seconds < maxTokenLife.Seconds() {
		life = time.Duration(seconds * float64(time.Second))
	}
	return answer.AccessToken, life, true, nil
}

// validToken accepts a non-empty token of visible ASCII characters: no
// space, CR, LF, NUL or other control, so it can't split the header.
func validToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c <= ' ' || c >= 0x7f {
			return false
		}
	}
	return true
}
