package platform

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFoldKeyMatchesEqualFold(t *testing.T) {
	samples := []string{"name", "NAME", "Name", "K", "k", "K", "s", "S", "ſ",
		"µ", "μ", "Μ", "Ǆ", "ǅ", "ǆ", "ẞ", "ß",
		"Compat_Key__c", "compat_key__C", "", "�", "à", "à"}
	for _, a := range samples {
		for _, b := range samples {
			if got, want := foldKey(a) == foldKey(b), strings.EqualFold(a, b); got != want {
				t.Errorf("foldKey(%q)==foldKey(%q) = %v, EqualFold = %v", a, b, got, want)
			}
		}
	}
}

func TestBodyCollapsesFoldedDuplicates(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"Name":"a","Key":1,"NAME":"b","key":2}`))
	data, err := body(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 2 || data["NAME"] != "b" || fmt.Sprint(data["key"]) != "2" {
		t.Fatalf("data = %#v", data)
	}
}

func TestBodyManyMembersIsLinear(t *testing.T) {
	var b strings.Builder
	b.WriteByte('{')
	for i := range 110000 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"%05d":0`, i)
	}
	b.WriteByte('}')
	start := time.Now()
	data, err := body(httptest.NewRequest("POST", "/", strings.NewReader(b.String())))
	if err != nil || len(data) != 110000 {
		t.Fatalf("len=%d err=%v", len(data), err)
	}
	// The quadratic version took minutes here; linear parsing takes well under a
	// second. The time limit is opt-in (TIMING_TESTS=1): runner speed varies.
	if d := time.Since(start); os.Getenv("TIMING_TESTS") == "1" && d > 10*time.Second {
		t.Fatalf("body took %v for 110,000 members", d)
	}
}
