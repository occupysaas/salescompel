package search

import (
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
)

func TestMembershipSQL(t *testing.T) {
	o := metadata.Object{Schema: "public", Table: "contacts", Fields: []metadata.Field{{Name: "LastModifiedDate", Column: "modified_at"}}}
	sql := matchSQL(o, false)
	if !strings.HasPrefix(sql, `SELECT t.record_id COLLATE "C"`) {
		t.Fatal(sql)
	}
	for _, forbidden := range []string{"ts_rank_cd", "GROUP BY", "ORDER BY", "JOIN", "LIMIT", "modified_at"} {
		if strings.Contains(sql, forbidden) {
			t.Fatal("membership must not rank, join or limit", sql)
		}
	}
	for _, predicate := range []string{"t.tenant_id=$1", "t.object_id=$2", "t.field_id=ANY($3::text[])", "t.terms @@ to_tsquery('simple',$4)"} {
		if !strings.Contains(sql, predicate) {
			t.Fatal("lost predicate", predicate, sql)
		}
	}
	if matchSQL(o, true) != rankSQL(o) {
		t.Fatal("ranked search must retain rank SQL")
	}
}

func TestSearchNeedsRanking(t *testing.T) {
	for _, text := range []string{"SELECT Id FROM Account", "SELECT Id FROM Account ORDER BY Name DESC"} {
		q, err := soql.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		for _, across := range []bool{false, true} {
			got := needsRanking(q, Request{RankAcrossObjects: across})
			if want := len(q.OrderBy) == 0 || across; got != want {
				t.Fatalf("%s across=%t got rank=%t", text, across, got)
			}
		}
	}
}

func TestMembershipRestrictionFailsClosedWithoutReadableFields(t *testing.T) {
	terms, err := ParseTerms("secretmarker")
	if err != nil {
		t.Fatal(err)
	}
	restriction := membershipRestriction(policy.Principal{}, metadata.Object{Name: "Contact"}, Request{Terms: terms})
	if restriction == nil || restriction.SQL != "SELECT NULL::text WHERE FALSE" || len(restriction.Args) != 0 {
		t.Fatal(restriction)
	}
}
