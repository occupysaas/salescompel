package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"salescompel/internal/layout"
	"testing"
	"time"
)

func TestProvisionLayouts(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	for _, oauth := range []bool{false, true} {
		t.Run(fmt.Sprint(oauth), func(t *testing.T) {
			tenant := fmt.Sprintf("layouts%d", time.Now().UnixNano())
			t.Cleanup(func() { s.pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", tenant) })
			if oauth {
				if _, e := s.CreateUser(ctx, tenant, tenant+"@example.com", "ValidPassword123!", "admin"); e != nil {
					t.Fatal(e)
				}
			} else {
				if e := s.Provision(ctx, "token-"+tenant, Principal{Tenant: tenant, User: "admin", Role: "admin"}); e != nil {
					t.Fatal(e)
				}
			}
			rows, e := s.pool.Query(ctx, "SELECT o.api_name,l.body FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.tenant_id=l.tenant_id AND o.id=l.object_id WHERE l.tenant_id=$1", tenant)
			if e != nil {
				t.Fatal(e)
			}
			defer rows.Close()
			n := 0
			for rows.Next() {
				var object string
				var raw []byte
				var b layout.Body
				if e = rows.Scan(&object, &raw); e != nil {
					t.Fatal(e)
				}
				if e = json.Unmarshal(raw, &b); e != nil || !reflect.DeepEqual(b, layout.DefaultBody(object)) {
					t.Fatal(object, b, e)
				}
				n++
			}
			if e = rows.Err(); e != nil || n != 11 {
				t.Fatalf("layouts=%d error=%v", n, e)
			}
		})
	}
}
