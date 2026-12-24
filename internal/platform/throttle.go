package platform

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"salescompel/internal/ratelimit"
)

// throttledOAuthError names the refusal on the OAuth endpoints. RFC 6749
// section 5.2 has no code for it; the name is the one of section 4.1.2.1.
var throttledOAuthError = &oauthError{Code: "temporarily_unavailable", Description: "Too many requests. Wait and try again."}

// newThrottleLog bounds the log lines about refusals, so that a flood of
// refused requests does not become a flood of log lines.
func newThrottleLog(now func() time.Time) *ratelimit.Limiter {
	return ratelimit.New(1, 10, 2, now)
}

// authThrottled says whether a pre-auth route counts against the address
// throttle: every one does that checks a credential or stores a row. The
// exceptions are listed, so a new route is throttled unless it is added
// here.
func authThrottled(requestPath string) bool {
	switch requestPath {
	case "/.well-known/openid-configuration", "/services/oauth2/authorize.css", sessionPath + "/start":
		return false
	}
	return true
}

// refuseAuth answers 429 when the client address has no token left. It
// reports whether it answered. The answer is the same whatever the request
// holds, and no database work is done for it.
func (o Options) refuseAuth(w http.ResponseWriter, r *http.Request, requestPath string) bool {
	if o.AuthLimiter == nil || !authThrottled(requestPath) {
		return false
	}
	addr, ignored := clientAddr(r, o.TrustedProxies)
	if ignored {
		o.forwardedIgnored.Do(logForwardedIgnored)
	}
	ok, retryAfter := o.AuthLimiter.Allow(addr)
	if ok {
		return false
	}
	o.announceThrottle(w, "auth", retryAfter)
	switch {
	case requestPath == "/services/oauth2/authorize", requestPath == sessionRequestPath, strings.HasPrefix(requestPath, AuthCallbackPath): // a person's browser
		renderOAuthPage(w, r, http.StatusTooManyRequests, "", "", "", "oauth.throttled")
	case strings.HasPrefix(requestPath, sessionPath+"/"):
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": throttledOAuthError.Code})
	default:
		writeJSON(w, http.StatusTooManyRequests, throttledOAuthError)
	}
	return true
}

// logForwardedIgnored is the one line about a peer outside --trusted-proxy
// that sent X-Forwarded-For. Behind an unnamed proxy every client shares the
// proxy's bucket, and a start-up check can't see that. Any client may send
// the header, so the line names no address and comes once per process. It
// does not start with "throttle:", which marks a refusal (the acceptance
// step limits/defaults-do-not-trip reads those lines).
func logForwardedIgnored() {
	log.Printf("client address: ignored X-Forwarded-For from an address outside --trusted-proxy. " +
		"If a reverse proxy or load balancer stands in front of serve, name its range with --trusted-proxy; " +
		"until then all its clients share one sign-in throttle (--auth-rate)")
}

// announceThrottle sets Retry-After and logs which throttle refused, without
// the address or the user.
func (o Options) announceThrottle(w http.ResponseWriter, kind string, retryAfter time.Duration) {
	w.Header().Set("Retry-After", strconv.FormatInt(int64(retryAfter/time.Second), 10))
	if ok, _ := o.throttleLog.Allow(kind); ok {
		log.Printf("throttle: %s", kind)
	}
}

const (
	userThrottledCode    = "REQUEST_LIMIT_EXCEEDED"
	userThrottledMessage = "Too many requests from this user. Wait and try again."
)

// refuseUser asks for one token of the authenticated caller's bucket. When
// there is none it sets Retry-After, logs, and lets refuse write the answer.
// It comes before the request is counted toward DailyApiRequests.
func (o Options) refuseUser(w http.ResponseWriter, p Principal, refuse func(code, message string)) bool {
	// PostgreSQL text holds no NUL, so two callers never share a key.
	ok, retryAfter := o.UserLimiter.Allow(p.Tenant + "\x00" + p.User)
	if ok {
		return false
	}
	o.announceThrottle(w, "user", retryAfter)
	refuse(userThrottledCode, userThrottledMessage)
	return true
}
