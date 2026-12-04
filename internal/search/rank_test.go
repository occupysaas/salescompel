package search

import (
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func TestRankSQLCatalogTimestamp(t *testing.T) {
	o := metadata.Object{Schema: "public", Table: "accounts"}
	plain := rankSQL(o)
	if strings.Contains(plain, "JOIN") || strings.Contains(plain, `"public"."accounts"`) {
		t.Fatal("undated ranking must not join record rows; SOQL performs the security-filtered load", plain)
	}
	if !strings.Contains(plain, `ORDER BY 2 DESC,t.record_id COLLATE "C" ASC`) || strings.Contains(plain, "last_modified_date") {
		t.Fatal(plain)
	}
	o.Fields = []metadata.Field{{Name: "LastModifiedDate", Column: "modified_at"}}
	dated := rankSQL(o)
	if !strings.Contains(dated, "WITH ranked AS MATERIALIZED") || !strings.Contains(dated, `ORDER BY 2 DESC,r."modified_at" DESC NULLS LAST,t.record_id COLLATE "C" ASC`) || strings.Contains(dated, `GROUP BY t.record_id,r.`) {
		t.Fatal("dated ranking must aggregate fields before joining each record once", dated)
	}
	for _, sql := range []string{plain, dated} {
		for _, predicate := range []string{"t.tenant_id=$1", "t.object_id=$2", "t.field_id=ANY($3::text[])", "t.terms @@ to_tsquery('simple',$4)"} {
			if !strings.Contains(sql, predicate) {
				t.Fatal("lost security/match predicate", predicate, sql)
			}
		}
		if strings.Contains(sql, "LIMIT") || strings.Contains(sql, "OFFSET") {
			t.Fatal("cursor query must rank once with no paging or candidate cap", sql)
		}
	}
}

func TestSelectedRankSQLRestrictsBeforeAggregation(t *testing.T) {
	for _, o := range []metadata.Object{{}, {Fields: []metadata.Field{{Name: "LastModifiedDate", Column: "modified_at"}}}} {
		sql := selectedRankSQL(o)
		if !strings.Contains(sql, `AND t.record_id=ANY($6::text[]) GROUP BY`) {
			t.Fatal(sql)
		}
		for _, predicate := range []string{"t.tenant_id=$1", "t.object_id=$2", "t.field_id=ANY($3::text[])", "t.terms @@ to_tsquery('simple',$4)"} {
			if !strings.Contains(sql, predicate) {
				t.Fatal("lost security predicate", sql)
			}
		}
	}
}
