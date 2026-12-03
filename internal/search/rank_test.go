package search

import (
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func TestRankSQLCatalogTimestamp(t *testing.T) {
	o := metadata.Object{Schema: "public", Table: "accounts"}
	plain := rankSQL(o)
	if !strings.Contains(plain, "ORDER BY 2 DESC,t.record_id ASC") || strings.Contains(plain, "last_modified_date") {
		t.Fatal(plain)
	}
	o.Fields = []metadata.Field{{Name: "LastModifiedDate", Column: "modified_at"}}
	dated := rankSQL(o)
	if !strings.Contains(dated, `ORDER BY 2 DESC,r."modified_at" DESC,t.record_id ASC`) || !strings.Contains(dated, `GROUP BY t.record_id,r."modified_at"`) {
		t.Fatal(dated)
	}
}
