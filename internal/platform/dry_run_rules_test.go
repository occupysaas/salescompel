package platform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/dryrun"
)

// previewRule dry-runs one active Opportunity rule over ten exported rows
// with Amount 0..9, plus any extra CSV lines.
func previewRule(t *testing.T, source string, extra ...string) dryrun.Item {
	t.Helper()
	s := testStore(t)
	p := dryTenant(t, s)
	dir := t.TempDir()
	put := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	meta := filepath.Join(dir, "metadata")
	if err := os.MkdirAll(filepath.Join(meta, "objects"), 0700); err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(meta, "package.xml"), "<Package><types><members>*</members><name>CustomObject</name></types><version>65.0</version></Package>")
	put(filepath.Join(meta, "objects", "Opportunity.object"), "<CustomObject><validationRules><fullName>Example</fullName><active>true</active><errorConditionFormula>"+source+"</errorConditionFormula><errorMessage>Refused</errorMessage></validationRules></CustomObject>")
	zip := filepath.Join(dir, "metadata.zip")
	zipFolder(t, meta, zip)
	var rows strings.Builder
	rows.WriteString("Id,Amount\n")
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&rows, "006%012d,%d\n", i, i)
	}
	for _, line := range extra {
		rows.WriteString(line + "\n")
	}
	input := filepath.Join(dir, "input")
	if err := os.Mkdir(input, 0700); err != nil {
		t.Fatal(err)
	}
	csv := filepath.Join(input, "Opportunity.csv")
	put(csv, rows.String())
	rep, err := s.DryRun(context.Background(), DryRunOptions{Tenant: p.Tenant, Inputs: []string{input}, Metadata: zip})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range rep.Items {
		if it.Type == "ValidationRule" {
			return it
		}
	}
	t.Fatalf("missing rule: %+v", rep.Items)
	return dryrun.Item{}
}

func TestDryRunUnsupportedRule(t *testing.T) {
	it := previewRule(t, "$Profile.Name = 'Admin'")
	if it.Code != "validation-rule-unsupported" || it.Severity != dryrun.Blocker || !strings.Contains(strings.ToLower(it.Message), "global") {
		t.Fatal(it)
	}
}

func TestDryRunRejectsRows(t *testing.T) {
	it := previewRule(t, "AND(ISNEW(), Amount > 6)")
	if it.Code != "validation-rule-rejects-rows" || it.Severity != dryrun.Warning || it.Rows == nil || *it.Rows != 3 || len(it.ExampleIDs) != 3 || it.ExampleIDs[0] != "006000000000007" {
		t.Fatal(it)
	}
}

func TestDryRunCleanRuleSupported(t *testing.T) {
	it := previewRule(t, "Amount > 10")
	if it.Classification != dryrun.Supported || it.Severity != dryrun.Info || it.Code != "" || it.Rows != nil || len(it.ExampleIDs) != 0 {
		t.Fatal(it)
	}
}

func TestDryRunChangeFunctionsUntestable(t *testing.T) {
	for _, f := range []string{"ISCHANGED(Amount)", "PRIORVALUE(Amount) > 1"} {
		it := previewRule(t, f)
		if it.Classification != dryrun.Supported || !strings.Contains(it.Message, "can't be tested against the export") {
			t.Fatal(it)
		}
	}
}

func TestDryRunRuleSkipsInvalidValues(t *testing.T) {
	it := previewRule(t, "Amount > 6", "006000000000010,not a number")
	if it.Code != "validation-rule-rejects-rows" || it.Rows == nil || *it.Rows != 3 || it.NotEvaluated != 1 {
		t.Fatal(it)
	}
}
