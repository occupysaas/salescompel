package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// rollupHTTP is a write fixture whose tenant has a custom master Rm__c and
// a custom detail Rd__c: Master__c (master-detail to Rm__c), Amount__c
// Number(18,0) and Stage__c Picklist (Open, Won). Rm__c carries Total__c,
// the sum of Amount__c over Won rows, and Lines__c, the count of all rows.
type rollupHTTP struct {
	writeFixture
	ids map[string]string // roll-up field name to field id
}

func newRollupHTTP(t *testing.T) rollupHTTP {
	t.Helper()
	f := rollupHTTP{writeFixture: newWriteFixture(t), ids: map[string]string{}}
	ctx := context.Background()
	for _, in := range []metadata.ObjectInput{
		{Name: "Rm__c", Label: "Rollup master", PluralLabel: "Rollup masters"},
		{Name: "Rd__c", Label: "Rollup detail", PluralLabel: "Rollup details"},
	} {
		o, e := metadata.CreateObject(ctx, f.s.pool, f.tenant, in)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { f.s.pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+o.TableSQL()+" CASCADE") })
	}
	stages := []metadata.PicklistValue{{Value: "Open", Label: "Open", Active: true}, {Value: "Won", Label: "Won", Active: true}}
	for _, in := range []metadata.FieldInput{
		{Object: "Rd__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Rm__c"},
		{Object: "Rd__c", Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18, Scale: 0},
		{Object: "Rd__c", Name: "Stage__c", Label: "Stage", Type: "Picklist", Values: stages},
	} {
		if _, e := metadata.CreateField(ctx, f.s.pool, f.tenant, in); e != nil {
			t.Fatalf("%s.%s: %v", in.Object, in.Name, e)
		}
	}
	f.addRollup("Total__c", "sum", "Amount__c", metadata.SummaryFilter{Field: "Stage__c", Operation: "equals", Value: "Won"})
	f.addRollup("Lines__c", "count", "")
	return f
}

// addRollup creates a roll-up field name on Rm__c over Rd__c.Master__c and
// records its field id.
func (f rollupHTTP) addRollup(name, op, field string, filters ...metadata.SummaryFilter) {
	f.t.Helper()
	in := metadata.FieldInput{Object: "Rm__c", Name: name, Label: strings.TrimSuffix(name, "__c"), Type: "RollupSummary",
		Summary: &metadata.Summary{Detail: "Rd__c", ForeignKey: "Master__c", Operation: op, Field: field, Filters: filters}}
	fd, e := metadata.CreateField(context.Background(), f.s.pool, f.tenant, in)
	if e != nil {
		f.t.Fatalf("roll-up %s: %v", name, e)
	}
	f.ids[name] = fd.ID
}

// master creates an Rm__c record named name through REST.
func (f rollupHTTP) master(name string) string {
	f.t.Helper()
	return f.created("Rm__c", fmt.Sprintf(`{"Name":%q}`, name))
}

// detailJSON is the REST body of an Rd__c row under master; stage "" leaves
// Stage__c empty.
func detailJSON(master string, amount string, stage string) string {
	body := fmt.Sprintf(`"Name":"d","Master__c":%q,"Amount__c":%s`, master, amount)
	if stage != "" {
		body += fmt.Sprintf(`,"Stage__c":%q`, stage)
	}
	return "{" + body + "}"
}

// numText renders a JSON number or string value as plain text; nil is
// "NULL".
func numText(v any) string {
	switch n := v.(type) {
	case nil:
		return "NULL"
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64)
	case string:
		return n
	}
	return fmt.Sprint(v)
}

// values reads the master's Total__c and Lines__c through SOQL.
func (f rollupHTTP) values(master string) (total, lines string) {
	f.t.Helper()
	code, body := f.query("SELECT Total__c, Lines__c FROM Rm__c WHERE Id = '" + master + "'")
	m, _ := body.(map[string]any)
	list, _ := m["records"].([]any)
	if code != 200 || len(list) != 1 {
		f.t.Fatalf("read %s: %d %v", master, code, body)
	}
	row := list[0].(map[string]any)
	return numText(row["Total__c"]), numText(row["Lines__c"])
}

// want fails unless the master's Total__c and Lines__c are total and lines.
func (f rollupHTTP) want(step, master, total, lines string) {
	f.t.Helper()
	if gotTotal, gotLines := f.values(master); gotTotal != total || gotLines != lines {
		f.t.Fatalf("%s: Total__c %s and Lines__c %s, want %s and %s", step, gotTotal, gotLines, total, lines)
	}
}

// setJobs replaces the tenant's roll-up job rows, as the owner with the
// tenant set (metadata.OwnerTx), with one row per field name in the given
// status. No name leaves no open job.
func (f rollupHTTP) setJobs(status string, names ...string) {
	f.t.Helper()
	ctx := context.Background()
	e := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "DELETE FROM sc_setup.rollup_jobs WHERE tenant_id=$1", f.tenant); e != nil {
			return e
		}
		for i, name := range names {
			if _, e := tx.Exec(ctx, `INSERT INTO sc_setup.rollup_jobs(tenant_id,id,field_id,definition,status) VALUES($1,$2,$3,'{}'::jsonb,$4)`,
				f.tenant, fmt.Sprintf("job-%d", i), f.ids[name], status); e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		f.t.Fatal(e)
	}
}

// dropGrant deletes one sc_setup grant row (object_permissions or
// field_permissions) and bumps the permission revision, as revoke does.
func (f rollupHTTP) dropGrant(table, id string) {
	f.t.Helper()
	ctx := context.Background()
	tx, e := f.s.pool.Begin(ctx)
	if e != nil {
		f.t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	for _, step := range []struct {
		sql  string
		args []any
	}{
		{"SELECT set_config('salescompel.tenant_id',$1,true)", []any{f.tenant}},
		{"DELETE FROM sc_setup." + table + " WHERE tenant_id=$1 AND id=$2", []any{f.tenant, id}},
		{"UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", []any{f.tenant}},
	} {
		tag, e := tx.Exec(ctx, step.sql, step.args...)
		if e != nil {
			f.t.Fatalf("%s: %v", step.sql, e)
		}
		if strings.HasPrefix(step.sql, "DELETE") && tag.RowsAffected() != 1 {
			f.t.Fatalf("%s: %d rows", step.sql, tag.RowsAffected())
		}
	}
	if e = tx.Commit(ctx); e != nil {
		f.t.Fatal(e)
	}
}

// rollupsRaw sends GET candidate/sobjects/{object}/rollups as actor and
// returns the status and raw body.
func rollupsRaw(actor readFixture, object string) (int, []byte) {
	actor.t.Helper()
	r := httptest.NewRequest("GET", apiBase+"candidate/sobjects/"+object+"/rollups", nil)
	r.Header.Set("Authorization", "Bearer "+actor.token)
	w := httptest.NewRecorder()
	actor.h.ServeHTTP(w, r)
	return w.Code, w.Body.Bytes()
}

// rollupItems returns the listed roll-ups by name, each as its raw JSON
// object, in response order.
func rollupItems(t *testing.T, actor readFixture, object string) ([]string, map[string]json.RawMessage) {
	t.Helper()
	code, raw := rollupsRaw(actor, object)
	var out struct {
		Rollups []json.RawMessage `json:"rollups"`
	}
	if code != 200 || json.Unmarshal(raw, &out) != nil || out.Rollups == nil {
		t.Fatalf("rollups %s: %d %s", object, code, raw)
	}
	names, items := []string{}, map[string]json.RawMessage{}
	for _, item := range out.Rollups {
		var head struct {
			Name string `json:"name"`
		}
		if e := json.Unmarshal(item, &head); e != nil {
			t.Fatal(e)
		}
		names, items[head.Name] = append(names, head.Name), item
	}
	return names, items
}

// rollupGrants are the object and field grants a reader of the roll-ups
// needs; a key is an object name or "Object.Field".
var rollupGrants = []string{"Rm__c", "Rd__c", "Rm__c.Total__c", "Rm__c.Lines__c", "Rd__c.Amount__c", "Rd__c.Stage__c"}

// reader creates a Standard User holding a permission set with every grant
// of rollupGrants except skip (an object skips its fields too), and returns
// the user and the record id of each grant made. skip "" grants everything.
func (f rollupHTTP) reader(name, skip string) (readFixture, map[string]string) {
	f.t.Helper()
	user := f.newUser(name, "Standard User")
	set := f.created("PermissionSet", fmt.Sprintf(`{"Name":"Rollup_%s","Label":"Rollup %s"}`, name, name))
	made := map[string]string{}
	for _, g := range rollupGrants {
		if skip != "" && (g == skip || strings.HasPrefix(g, skip+".")) {
			continue
		}
		if object, _, isField := strings.Cut(g, "."); isField {
			made[g] = f.created("FieldPermissions", fmt.Sprintf(`{"ParentId":%q,"SobjectType":%q,"Field":%q,"PermissionsRead":true}`, set, object, g))
		} else {
			made[g] = f.created("ObjectPermissions", fmt.Sprintf(`{"ParentId":%q,"SobjectType":%q,"PermissionsRead":true}`, set, g))
		}
	}
	f.created("PermissionSetAssignment", fmt.Sprintf(`{"AssigneeId":%q,"PermissionSetId":%q}`, user.user, set))
	return user, made
}
