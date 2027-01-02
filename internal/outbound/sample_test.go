package outbound

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The unit tests of the acceptance steps (compat/clients/node) read these files
// as what a candidate sends, so that the steps' checks and this package can't
// drift apart unseen. The names, ids and values are those of
// test/helpers/outbound-message-fake.ts there.
func TestAcceptanceSamples(t *testing.T) {
	t.Parallel()
	columns := []Column{{"Name", "string"}, {"CloseDate", "date"}, {"Amount", "double"}, {"NextStep", "string"}}
	wsdl, err := WSDL("Opportunity", columns, "http://127.0.0.1:40198/p98/abc123")
	if err != nil {
		t.Fatal(err)
	}
	h := Header{OrgID: "00D000000000000AAA", ActionID: "04k000000000000AAA",
		EnterpriseURL: "https://crm.example.com/services/Soap/c/65.0/00D000000000000AAA",
		PartnerURL:    "https://crm.example.com/services/Soap/u/65.0/00D000000000000AAA",
		Object:        "Opportunity", Columns: columns}
	envelope, n, err := Envelope(h, []Notification{{ID: "04l000000000000AAA", RecordID: "006000000000000AAA", Values: map[string]any{
		"Name": "P98 Deal abc123 paper & ink", "CloseDate": "2030-01-01", "Amount": json.Number("1250.5"), "NextStep": nil}}})
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	for name, got := range map[string][]byte{"notification.wsdl": wsdl, "notification.xml": envelope} {
		path := filepath.Join("../../compat/fixtures/plan-98", name)
		if os.Getenv("UPDATE_GOLDEN") != "" {
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil || string(want) != string(got) {
			t.Errorf("%s isn't what this package writes (%v); rerun with UPDATE_GOLDEN=1 and review", path, err)
		}
	}
}
