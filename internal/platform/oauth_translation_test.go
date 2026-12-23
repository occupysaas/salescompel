package platform

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthorizeLocalizedFailures(t *testing.T) {
	for _, tc := range []struct{ header, lang, dir, phrase string }{
		{"fr-CA", "fr", "ltr", "application"},
		{"de-AT", "de", "ltr", "Anwendung"},
		{"pt-BR", "pt-BR", "ltr", "aplicativo"},
		{"he-IL", "he", "rtl", "יישום"},
		{"zz", "en-US", "ltr", "application"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			for _, kind := range []string{"duplicate", "redirect"} {
				r := httptest.NewRequest("POST", "/services/oauth2/authorize", strings.NewReader("decision=a&decision=b"))
				r.Header.Set("Accept-Language", tc.header)
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				w := httptest.NewRecorder()
				if kind == "duplicate" {
					handleAuthorize(nil, Options{}, w, r)
				} else {
					oauthRedirect(w, r, AuthRequest{RedirectURI: "%"}, "error", "invalid_request")
				}
				body := w.Body.String()
				htmlTag := `<html lang="` + tc.lang + `" dir="` + tc.dir + `">`
				if w.Code != 400 || w.Header().Get("Content-Language") != tc.lang ||
					!strings.Contains(body, htmlTag) || !strings.Contains(body, tc.phrase) ||
					!strings.Contains(body, `role="alert"`) || strings.Contains(body, "<form") {
					t.Errorf("%s: %d %s", kind, w.Code, body)
				}
			}
		})
	}
}

func TestOAuthMalformedTokenFormStillReturnsJSON(t *testing.T) {
	r := httptest.NewRequest("POST", "/services/oauth2/token", strings.NewReader("grant_type=a&grant_type=b"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept-Language", "fr")
	w := httptest.NewRecorder()
	if _, ok := oauthForm(w, r); ok || w.Code != 400 || !strings.Contains(w.Body.String(), `"error":"invalid_request"`) {
		t.Fatalf("token error: %d %s", w.Code, w.Body.String())
	}
}

func TestOAuthConsentAndRecovery(t *testing.T) {
	r := httptest.NewRequest("GET", "/services/oauth2/authorize", nil)
	r.Header.Set("Accept-Language", "fr-CA, en;q=0.5")
	w := httptest.NewRecorder()
	renderOAuthPage(w, r, 200, "Example", "id", "email", "")
	if !strings.Contains(w.Body.String(), "confiance") || !strings.Contains(w.Body.String(), "adresse e-mail") {
		t.Fatal(w.Body.String())
	}
	w = httptest.NewRecorder()
	renderOAuthPage(w, r, 400, "Example", "", "", "oauth.issueFailed")
	if !strings.Contains(w.Body.String(), "Revenez à l’application") || strings.Contains(w.Body.String(), "identifiants") {
		t.Fatal(w.Body.String())
	}
}
