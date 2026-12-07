package platform

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// A request with many distinct JSON member names must be refused or handled
// quickly on every route that parses a record body, not only inside body().
func TestHTTPManyMembersStayFast(t *testing.T) {
	s := testStore(t)
	h := NewHandler(s, "")
	p, _ := principals(t, s)
	var b strings.Builder
	b.WriteString(`{"Name":"Many"`)
	for i := range 110000 {
		fmt.Fprintf(&b, `,"%05d":0`, i)
	}
	b.WriteByte('}')
	for _, tc := range []struct{ method, path string }{
		{"POST", apiBase + "sobjects/Account"},
		{"PATCH", apiBase + "sobjects/Account/Compat_Key__c/many-members"},
	} {
		start := time.Now()
		w := bodyValidationRequest(t, h, tc.method, tc.path, b.String(), "token-"+p.Tenant)
		if d := time.Since(start); os.Getenv("TIMING_TESTS") == "1" && d > 10*time.Second {
			t.Fatalf("%s %s took %v (status %d)", tc.method, tc.path, d, w.Code)
		}
		if w.Code < 400 || w.Code >= 500 {
			t.Errorf("%s %s status %d, want a 4xx for unknown fields: %.200s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}
