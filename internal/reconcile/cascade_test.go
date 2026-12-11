package reconcile

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// editedFixture copies the clean fixture, rewrites the named files with edit
// and returns it zipped, as the clean fixture is loaded.
func editedFixture(t *testing.T, edit map[string]func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(fixtures, "clean"))); err != nil {
		t.Fatal(err)
	}
	for name, fn := range edit {
		path := filepath.Join(dir, name)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, []byte(fn(string(b))), 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "input.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	if err = w.AddFS(os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(w.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return path
}

// A line item that fails to load lowers its opportunity's Amount and, through
// it, the campaign's opportunity totals. Both follow from the one failed row.
func TestReconcileDerivedCascadesToCampaign(t *testing.T) {
	input := editedFixture(t, map[string]func(string) string{
		"OpportunityLineItem.csv": func(s string) string {
			return strings.Replace(s, "00kLI0000000002YAA,006OP0000000001YAA,01uPE0000000002YAA", "00kLI0000000002YAA,006OP0000000001YAA,01uPE0000000099YAA", 1)
		},
		"Opportunity.csv": func(s string) string {
			lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
			for i := range lines {
				switch {
				case i == 0:
					lines[i] += ",CampaignId"
				case strings.HasPrefix(lines[i], "006OP0000000001YAA,"):
					lines[i] += ",701CP0000000001YAA"
				default:
					lines[i] += ","
				}
			}
			return strings.Join(lines, "\n") + "\n"
		},
		"Campaign.csv": func(s string) string {
			lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
			for i := range lines {
				switch {
				case i == 0:
					lines[i] += ",AmountAllOpportunities"
				case strings.HasPrefix(lines[i], "701CP0000000001YAA,"):
					lines[i] += ",180"
				default:
					lines[i] += ",0"
				}
			}
			return strings.Join(lines, "\n") + "\n"
		},
	})
	tt, o, l := fixtureInput(t, input)
	o.RunID = l.Run.ID
	r := tt.check(o, 0)
	if r.result("OpportunityLineItem").Absent != 1 || r.result("Opportunity").Codes[CodeDerivedChildMissing] != 1 || r.result("Campaign").Codes[CodeDerivedChildMissing] != 1 {
		t.Fatalf("objects %+v", r.Objects)
	}
}
