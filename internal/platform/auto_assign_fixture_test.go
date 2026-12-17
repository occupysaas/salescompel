package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
)

// Lead assignment rule fixtures for the HTTP tests (Plan 76). Users, records
// and rules are synthetic.

// assignHTTP is a tenant whose administrator (Modify All Data) sends the
// requests, with two Standard Users A and B who read Leads, and two Lead
// rules: R1, active, [LeadSource equals Web -> A; catch-all -> B]; R2,
// inactive, [catch-all -> A].
type assignHTTP struct {
	writeFixture
	ua, ub readFixture       // users A and B, each with their own token
	rules  map[string]string // rule ID by name
}

func newAssignHTTP(t *testing.T) assignHTTP {
	t.Helper()
	w := newWriteFixture(t)
	f := assignHTTP{writeFixture: w}
	f.ua = w.newUser("assign-a", "Standard User")
	f.ub = w.newUser("assign-b", "Standard User")
	f.rules = installLeadRules(w.readFixture, "R1",
		leadRule("R1", leadEntry(f.ua.user, assignment.Criterion{Field: "Lead.LeadSource", Operation: "equals", Value: "Web"}), leadEntry(f.ub.user)),
		leadRule("R2", leadEntry(f.ua.user)))
	return f
}

// leadRule is a Lead rule with its entries numbered in order.
func leadRule(name string, entries ...assignment.Entry) assignment.Rule {
	for i := range entries {
		entries[i].Order = i + 1
	}
	return assignment.Rule{Object: "Lead", Name: name, Entries: entries}
}

// leadEntry assigns to user (an ID); without criteria it is a catch-all.
func leadEntry(user string, criteria ...assignment.Criterion) assignment.Entry {
	return assignment.Entry{AssignedTo: user, AssignedToType: "User", Criteria: criteria}
}

// installLeadRules makes rules f's tenant's Lead rules, as a deploy would,
// activates the one named active ("" activates none) and returns each rule's
// ID by name.
func installLeadRules(f readFixture, active string, rules ...assignment.Rule) map[string]string {
	f.t.Helper()
	ctx := context.Background()
	for i := range rules {
		rules[i].Position = i
	}
	ids := map[string]string{}
	err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		stored, err := assignment.Replace(ctx, tx, "Lead", rules, f.user)
		if err != nil {
			return err
		}
		for _, r := range stored {
			ids[r.Name] = r.ID
		}
		if active == "" {
			return nil
		}
		id, ok := ids[active]
		if !ok {
			return fmt.Errorf("no rule %q to activate", active)
		}
		return assignment.SetActive(ctx, tx, id, true)
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return ids
}

// assignDo sends a request as the administrator with Sforce-Auto-Assign set
// to header (nil sends none) and decodes the JSON answer.
func (f assignHTTP) assignDo(method, path, body string, header *string) (int, any) {
	f.t.Helper()
	h := map[string]string{}
	if header != nil {
		h["Sforce-Auto-Assign"] = *header
	}
	w := f.send(method, path, body, h)
	var out any
	if w.Body.Len() > 0 {
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			f.t.Fatalf("%s %s: non-json response %s", method, path, w.Body.String())
		}
	}
	return w.Code, out
}

// hdr is a header value for assignDo.
func hdr(v string) *string { return &v }

// leadFields is the JSON members of a Lead create for company, without
// braces, so callers can add attributes.
func leadFields(company, source string) string {
	return fmt.Sprintf(`"LastName":"Assign","Company":%q,"LeadSource":%q`, company, source)
}

// postLead creates a Lead through sObject create and returns its ID.
func (f assignHTTP) postLead(company, source string, header *string) string {
	f.t.Helper()
	code, out := f.assignDo("POST", "sobjects/Lead", "{"+leadFields(company, source)+"}", header)
	if code != 201 {
		f.t.Fatalf("create Lead %s: %d %v", company, code, out)
	}
	return out.(map[string]any)["id"].(string)
}

// leadsNamed returns the OwnerId of every Lead of company, read as the
// administrator through SOQL.
func (f assignHTTP) leadsNamed(company string) []string {
	f.t.Helper()
	code, body := f.query("SELECT OwnerId FROM Lead WHERE Company = '" + company + "'")
	m, _ := body.(map[string]any)
	list, ok := m["records"].([]any)
	if code != 200 || !ok {
		f.t.Fatalf("Leads of %s: %d %v", company, code, body)
	}
	owners := []string{}
	for _, r := range list {
		owner, _ := r.(map[string]any)["OwnerId"].(string)
		owners = append(owners, owner)
	}
	return owners
}

// wantLeadOwner fails unless company has exactly one Lead, owned by want.
func (f assignHTTP) wantLeadOwner(what, company, want string) {
	f.t.Helper()
	if got := f.leadsNamed(company); len(got) != 1 || got[0] != want {
		f.t.Fatalf("%s: owners of %s are %v, want [%s]", what, company, got, want)
	}
}

// assignmentRows runs a query on AssignmentRule as u and returns its records.
func assignmentRows(u readFixture, q string) []map[string]any {
	u.t.Helper()
	code, body := u.do("GET", "query?q="+url.QueryEscape(q), "", false)
	m, _ := body.(map[string]any)
	list, ok := m["records"].([]any)
	if code != 200 || !ok {
		u.t.Fatalf("%s: %d %v", q, code, body)
	}
	out := []map[string]any{}
	for _, r := range list {
		out = append(out, r.(map[string]any))
	}
	return out
}
