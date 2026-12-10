package load

import (
	"strings"
	"testing"
)

func TestReadUserMapping(t *testing.T) {
	a, b, c := sfID("005000000000Um1"), sfID("005000000000Um2"), sfID("005000000000Um3")
	m, err := ReadUserMapping(strings.NewReader("\xef\xbb\xbfsourceuserid,TARGET\n" + a[:15] + ",Create\n" + b + ", SKIP \n" + c + ",someone@example.invalid\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m[a] != "create" || m[b] != "skip" || m[c] != "someone@example.invalid" || len(m) != 3 {
		t.Fatalf("mapping %v", m)
	}
	for name, body := range map[string]string{
		"empty":      "",
		"header":     "Id,Target\n",
		"not a user": "SourceUserId,Target\n" + sfID("001000000000Um1") + ",skip\n",
		"blank":      "SourceUserId,Target\n" + a + ",\n",
		"duplicate":  "SourceUserId,Target\n" + a + ",skip\n" + a[:15] + ",create\n",
		"columns":    "SourceUserId,Target\n" + a + ",skip,extra\n",
	} {
		if _, err := ReadUserMapping(strings.NewReader(body)); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "someone") {
			t.Errorf("%s: error names a target: %v", name, err)
		}
	}
}
