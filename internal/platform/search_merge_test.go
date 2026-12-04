package platform

import (
	"context"
	"fmt"
	"reflect"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/search"
	soqleng "salescompel/internal/soql"
	"testing"
)

func TestSearchRankAcrossObjectsRefillsWinningObject(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	if _, err := f.s.pool.Exec(ctx, `INSERT INTO accounts(tenant_id,id,name,owner_id) SELECT $1,'001'||lpad(n::text,12,'0')||'AAA','Globalmerge',$2 FROM generate_series(1,600) n`, f.tenant, f.user); err != nil {
		t.Fatal(err)
	}
	if err := as(t, f, f.user, func(s *Store, p Principal) error {
		o, e := p.Catalog.Object("Account")
		if e != nil {
			return e
		}
		field, e := p.Catalog.Field("Account", "Name")
		if e != nil {
			return e
		}
		return search.IndexField(ctx, s.tx, p.Tenant, o, field)
	}); err != nil {
		t.Fatal(err)
	}
	high := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Globalmerge Globalmerge"})
	low := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Other", "Email": "globalmerge@example.invalid"})
	req := search.Request{RankAcrossObjects: true, Limit: 602, LimitSet: true}
	terms, e := search.ParseTerms("globalmerge")
	if e != nil {
		t.Fatal(e)
	}
	req.Terms = terms
	// Reverse RETURNING order to prove global relevance overrides object order.
	for _, text := range []string{"SELECT Id,Name FROM Contact LIMIT 602", "SELECT Id,Name FROM Account LIMIT 602"} {
		q, e := soqleng.Parse(text)
		if e != nil {
			t.Fatal(e)
		}
		req.Objects = append(req.Objects, search.ObjectSearch{Query: q})
	}
	var rows []map[string]any
	if e = as(t, f, f.user, func(s *Store, p Principal) error {
		snap, e := metadata.Load(ctx, s.tx, p.Tenant)
		if e != nil {
			return e
		}
		execution, e := policy.ForAPI(p, "65.0")
		if e != nil {
			return e
		}
		rows, e = search.Execute(ctx, s.tx, execution, snap, req)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	want := []string{high}
	for n := 1; n <= 600; n++ {
		want = append(want, fmt.Sprintf("001%012dAAA", n))
	}
	want = append(want, low)
	if !reflect.DeepEqual(searchIDs(rows), want) {
		t.Fatalf("global merge rows=%d, expected high contact, all 600 accounts, low contact", len(rows))
	}
	// No RETURNING uses the same merge, with root record shapes and global limit.
	got := searchAs(t, f, f.user, "globalmerge", "")
	if len(got) != 202 || got[0]["Id"] != high || got[len(got)-1]["Id"] != low {
		t.Fatal("no RETURNING merge", len(got))
	}
}
