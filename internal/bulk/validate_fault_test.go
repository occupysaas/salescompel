package bulk

import (
	"strings"
	"testing"

	"salescompel/internal/soql"
)

// F48-15: text Parse refuses for its size is not lexed for a better message.
func TestParseFaultOversized(t *testing.T) {
	text := "update " + strings.Repeat("(", 1<<20)
	_, e := soql.Parse(text)
	if e == nil {
		t.Fatal("Parse accepted oversized text")
	}
	const want = "Query parsing error: query is too complicated"
	if got := parseFault(text, e).Error(); !strings.Contains(got, want) {
		t.Fatalf("error = %q, want %q", got, want)
	}
}
