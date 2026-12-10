package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryLoadCodeHasDocHeading keeps docs/migration/dry-run-codes.md in
// step with the codes the load report can show.
func TestEveryLoadCodeHasDocHeading(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "migration", "dry-run-codes.md"))
	if err != nil {
		t.Fatal(err)
	}
	for code := range codeMessages {
		if code != strings.ToLower(code) {
			continue // record service codes are Salesforce's own
		}
		if !strings.Contains(string(doc), "\n## "+code+"\n") {
			t.Errorf("%s has no heading in dry-run-codes.md", code)
		}
	}
}
