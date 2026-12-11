package platform

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
)

const seamQueryPath = "query?q=SELECT+Id+FROM+Account"

func seamCreates(n int) []CompositeSubrequest {
	subs := make([]CompositeSubrequest, n)
	for i := range subs {
		subs[i] = sub31("POST", "sobjects/Account", fmt.Sprintf("c%d", i), map[string]any{"Name": "P51 seam"})
	}
	return subs
}

// seamChain is n0 an Account, then node i a Contact referencing node i-1.
func seamChain(prefix string, n int) []CompositeSubrequest {
	subs := []CompositeSubrequest{sub31("POST", "sobjects/Account", prefix+"0", map[string]any{"Name": "P51 chain"})}
	for i := 1; i < n; i++ {
		body := map[string]any{"LastName": "Chain", "AccountId": fmt.Sprintf("@{%s%d.id}", prefix, i-1)}
		subs = append(subs, sub31("POST", "sobjects/Contact", fmt.Sprintf("%s%d", prefix, i), body))
	}
	return subs
}

func seamBadCollections() CompositeSubrequest {
	return sub31("POST", "composite/sobjects", "coll", map[string]any{"records": []any{map[string]any{"Name": "x"}}})
}

func wantInvalidComposite(t *testing.T, what string, err error) {
	t.Helper()
	var api *APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "INVALID_COMPOSITE_REQUEST" {
		t.Fatalf("%s: %v, want 400 INVALID_COMPOSITE_REQUEST", what, err)
	}
}

func TestPlanSubrequestsLimits(t *testing.T) {
	l := planLimits{subrequests: 3, queries: 1, references: true}
	if _, err := planSubrequests(seamCreates(3), l); err != nil {
		t.Fatalf("3 creates: %v", err)
	}
	_, err := planSubrequests(seamCreates(4), l)
	wantInvalidComposite(t, "4 creates", err)
	_, err = planSubrequests([]CompositeSubrequest{sub31("GET", seamQueryPath, "q1", nil), sub31("GET", seamQueryPath, "q2", nil)}, l)
	wantInvalidComposite(t, "2 queries", err)
	l.subrequests = 500
	if _, err := planSubrequests(seamCreates(26), l); err != nil {
		t.Fatalf("26 creates: %v", err)
	}
	// POST /composite keeps the Plan 31 limits.
	if compositeLimits.subrequests != maxCompositeSubrequests || compositeLimits.queries != maxCompositeQueries ||
		compositeLimits.depth != 0 || !compositeLimits.references || compositeLimits.itemCollections || compositeLimits.sobjectOnly {
		t.Fatalf("compositeLimits changed: %+v", compositeLimits)
	}
}

func TestPlanSubrequestsDepth(t *testing.T) {
	l := planLimits{subrequests: 500, queries: 5, depth: 15, references: true}
	if _, err := planSubrequests(seamChain("n", 15), l); err != nil {
		t.Fatalf("depth 15: %v", err)
	}
	_, err := planSubrequests(seamChain("n", 16), l)
	wantInvalidComposite(t, "depth 16", err)
	unlimited := l
	unlimited.depth = 0
	if _, err := planSubrequests(seamChain("n", 16), unlimited); err != nil {
		t.Fatalf("depth 16 without limit: %v", err)
	}
	if _, err := planSubrequests(append(seamChain("a", 15), seamChain("b", 15)...), l); err != nil {
		t.Fatalf("two chains of 15: %v", err)
	}
}

func TestPlanSubrequestsLiteral(t *testing.T) {
	l := planLimits{subrequests: 25, queries: 5, references: false}
	plans, err := planSubrequests([]CompositeSubrequest{sub31("POST", "sobjects/Account", "lit", map[string]any{"Name": "@{a.id}"})}, l)
	if err != nil || len(plans) != 1 || !plans[0].literal || len(plans[0].refs) != 0 {
		t.Fatalf("literal body: %v %+v", err, plans)
	}
	_, err = planSubrequests([]CompositeSubrequest{sub31("GET", "sobjects/Account/@{a.id}", "lit", nil)}, l)
	wantInvalidComposite(t, "reference in URL", err)
	refs, err := planSubrequests([]CompositeSubrequest{sub31("POST", "sobjects/Account", "lit", map[string]any{"Name": "x"})}, compositeLimits)
	if err != nil || refs[0].literal {
		t.Fatalf("composite plans must not be literal: %v %+v", err, refs)
	}
}

func TestPlanSubrequestsCollectionsItemErr(t *testing.T) {
	subs := []CompositeSubrequest{seamBadCollections()}
	l := planLimits{subrequests: 25, queries: 5, references: true}
	_, err := planSubrequests(subs, l)
	wantInvalidComposite(t, "itemCollections false", err)
	l.itemCollections = true
	plans, err := planSubrequests(subs, l)
	if err != nil || len(plans) != 1 {
		t.Fatalf("itemCollections true: %v %+v", err, plans)
	}
	wantInvalidComposite(t, "stored itemErr", plans[0].itemErr)
}

func TestPlanSubrequestsSObjectOnly(t *testing.T) {
	l := planLimits{subrequests: 500, depth: 15, references: true, sobjectOnly: true}
	subs := []CompositeSubrequest{sub31("GET", seamQueryPath, "q", nil), seamBadCollections()}
	plans, err := planSubrequests(subs, l)
	if err != nil || len(plans) != 2 {
		t.Fatalf("sobjectOnly: %v %+v", err, plans)
	}
	for i, plan := range plans {
		if plan.route.kind != routeUnsupported || plan.itemErr != nil {
			t.Fatalf("plan %d: kind %d itemErr %v, want routeUnsupported", i, plan.route.kind, plan.itemErr)
		}
	}
	queries := make([]CompositeSubrequest, 6)
	for i := range queries {
		queries[i] = sub31("GET", seamQueryPath, fmt.Sprintf("q%d", i), nil)
	}
	if _, err := planSubrequests(queries, l); err != nil {
		t.Fatalf("six query nodes must not count toward queries: %v", err)
	}
	own := planLimits{subrequests: 500, queries: 5, depth: 15, references: true}
	plans, err = planSubrequests(subs[:1], own)
	if err != nil || plans[0].route.kind != routeQuery {
		t.Fatalf("query without sobjectOnly: %v %+v", err, plans)
	}
	_, err = planSubrequests(subs, own)
	wantInvalidComposite(t, "Collections without sobjectOnly", err)
}

// seamRun is the request path of Store.Composite with chosen plans: the
// tenant-scoped request transaction (s.within, which also loads the
// catalog) and begin over that transaction, as scopedComposite does.
type seamRun func(ctx context.Context, req CompositeRequest, plans []subPlan) (CompositeResponse, bool, error)

func seamStore(t *testing.T) (*Store, Principal, seamRun) {
	t.Helper()
	s := testStore(t)
	a, _ := principals(t, s)
	run := func(ctx context.Context, req CompositeRequest, plans []subPlan) (out CompositeResponse, halted bool, err error) {
		err = s.within(ctx, a, func(st *Store, p Principal) error {
			var e error
			out, halted, e = runComposite(ctx, st, p, req, plans, func(ctx context.Context) (pgx.Tx, error) { return st.begin(ctx) })
			return e
		})
		return out, halted, err
	}
	return s, a, run
}

func TestRunCompositeLiteralPlan(t *testing.T) {
	s, a, run := seamStore(t)
	ctx := context.Background()
	subs := []CompositeSubrequest{sub31("POST", "sobjects/Account", "lit", map[string]any{"Name": "@{a.id}"})}
	plans, err := planSubrequests(subs, planLimits{subrequests: 25, queries: 5, references: false})
	if err != nil {
		t.Fatal(err)
	}
	out, halted, err := run(ctx, CompositeRequest{CompositeRequest: subs}, plans)
	if err != nil || halted || len(out.CompositeResponse) != 1 || out.CompositeResponse[0].HTTPStatusCode != 201 {
		t.Fatalf("literal run: %v %v %+v", err, halted, out)
	}
	id := out.CompositeResponse[0].Body.(map[string]any)["id"].(string)
	row, err := s.Read(ctx, a, "Account", id, "Name")
	if err != nil || row["Name"] != "@{a.id}" {
		t.Fatalf("literal text not stored as is: %v %v", err, row)
	}
}

func TestRunCompositeItemErrPlan(t *testing.T) {
	s, a, run := seamStore(t)
	ctx := context.Background()
	subs := []CompositeSubrequest{seamBadCollections(), sub31("POST", "sobjects/Account", "after", map[string]any{"Name": "P51 after itemErr"})}
	plans, err := planSubrequests(subs, planLimits{subrequests: 25, queries: 5, references: true, itemCollections: true})
	if err != nil || plans[0].itemErr == nil {
		t.Fatalf("planning: %v %+v", err, plans)
	}
	var stored *APIError
	if !errors.As(plans[0].itemErr, &stored) {
		t.Fatalf("itemErr is not an APIError: %v", plans[0].itemErr)
	}
	out, halted, err := run(ctx, CompositeRequest{CompositeRequest: subs}, plans)
	if err != nil || halted {
		t.Fatalf("run: %v %v", err, halted)
	}
	r := out.CompositeResponse
	if r[0].HTTPStatusCode != 400 || entryCode(t, r[0]) != stored.Code || r[1].HTTPStatusCode != 201 {
		t.Fatalf("entries: %+v", r)
	}
	if countNamed(t, s, a, "P51 after itemErr") != 1 {
		t.Fatal("write after the item error lost")
	}
}

func TestRunCompositeSObjectOnly(t *testing.T) {
	s, a, run := seamStore(t)
	ctx := context.Background()
	subs := []CompositeSubrequest{
		sub31("GET", seamQueryPath, "q", nil),
		sub31("POST", "composite/sobjects", "coll", map[string]any{"records": []any{map[string]any{"attributes": map[string]any{"type": "Account"}, "Name": "P51 coll"}}}),
		sub31("POST", "sobjects/Account", "after", map[string]any{"Name": "P51 after sobjectOnly"}),
	}
	req := CompositeRequest{CompositeRequest: subs}
	plans, err := planSubrequests(subs, planLimits{subrequests: 500, depth: 15, references: true, sobjectOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	out, halted, err := run(ctx, req, plans)
	if err != nil || halted {
		t.Fatalf("run: %v %v", err, halted)
	}
	r := out.CompositeResponse
	for i := 0; i < 2; i++ {
		if r[i].HTTPStatusCode != 404 || entryCode(t, r[i]) != "NOT_FOUND" {
			t.Fatalf("entry %d: %+v", i, r[i])
		}
	}
	if r[2].HTTPStatusCode != 201 {
		t.Fatalf("entry 2: %+v", r[2])
	}
	if countNamed(t, s, a, "P51 coll") != 0 || countNamed(t, s, a, "P51 after sobjectOnly") != 1 {
		t.Fatal("sobjectOnly writes")
	}
	// Without sobjectOnly the same nodes run as their own routes.
	plans, err = planSubrequests(subs, planLimits{subrequests: 500, queries: 5, depth: 15, references: true})
	if err != nil {
		t.Fatal(err)
	}
	out, halted, err = run(ctx, req, plans)
	if err != nil || halted || out.CompositeResponse[0].HTTPStatusCode != 200 || out.CompositeResponse[1].HTTPStatusCode != 200 {
		t.Fatalf("contrast run: %v %v %+v", err, halted, out)
	}
	if countNamed(t, s, a, "P51 coll") != 1 {
		t.Fatal("Collections create without sobjectOnly did not run")
	}
}
