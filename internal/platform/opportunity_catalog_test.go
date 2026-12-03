package platform

import (
	"context"
	"salescompel/internal/metadata"
	"testing"
)

func TestOpportunitySeededGrants(t *testing.T) {
	f := newReadFixture(t)
	ctx := context.Background()
	tx, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.tenant); e != nil {
		t.Fatal(e)
	}
	for _, profile := range []string{"System Administrator", "Standard User", "Read Only", "Minimum Access"} {
		for _, o := range metadata.OpportunityObjects() {
			var count int
			var read, create, edit, del bool
			e = tx.QueryRow(ctx, `SELECT count(*),coalesce(bool_or(p.permissions_read),false),coalesce(bool_or(p.permissions_create),false),coalesce(bool_or(p.permissions_edit),false),coalesce(bool_or(p.permissions_delete),false)
    FROM sc_setup.object_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id
    WHERE p.tenant_id=$1 AND pr.name=$2 AND p.sobject_type=$3`, f.tenant, profile, o.Name).Scan(&count, &read, &create, &edit, &del)
			if e != nil {
				t.Fatal(e)
			}
			want := o.Name != "OpportunityHistory" && (profile == "Standard User" || profile == "Read Only")
			if read != want || create != (want && profile == "Standard User") || edit != create || del != create || (count == 1) != want {
				t.Fatal(profile, o.Name, count, read, create, edit, del)
			}
			for _, field := range o.Fields {
				var n int
				var r, w bool
				e = tx.QueryRow(ctx, `SELECT count(*),coalesce(bool_or(p.permissions_read),false),coalesce(bool_or(p.permissions_edit),false)
     FROM sc_setup.field_permissions p JOIN sc_setup.profiles pr ON pr.tenant_id=p.tenant_id AND pr.permission_set_id=p.parent_id
     WHERE p.tenant_id=$1 AND pr.name=$2 AND p.field=$3`, f.tenant, profile, o.Name+"."+field.Name).Scan(&n, &r, &w)
				if e != nil {
					t.Fatal(e)
				}
				allowed := want && metadata.Permissionable(field)
				if (n == 1) != allowed || r != allowed || w != (allowed && profile == "Standard User" && (field.Createable || field.Updateable)) {
					t.Fatal(profile, o.Name, field.Name, n, r, w)
				}
			}
		}
	}
	var n int
	if e = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM sc_setup.object_permissions WHERE tenant_id=$1 AND sobject_type IN ('OpportunityHistory','OpportunityStage'))+(SELECT count(*) FROM sc_setup.field_permissions WHERE tenant_id=$1 AND sobject_type IN ('OpportunityHistory','OpportunityStage'))`, f.tenant).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}

func TestOpportunityStageAPIRead(t *testing.T) {
	f := newReadFixture(t)
	f.profile("Standard User")
	code, body := f.query("SELECT ApiName, MasterLabel, SortOrder, DefaultProbability, IsClosed, IsWon, ForecastCategoryName FROM OpportunityStage WHERE IsActive = true ORDER BY SortOrder")
	if code != 200 {
		t.Fatal(code, body)
	}
	rows := body.(map[string]any)["records"].([]any)
	var stages []metadata.Stage
	for _, s := range metadata.OpportunityStages() {
		if s.IsActive {
			stages = append(stages, s)
		}
	}
	if len(rows) != len(stages) {
		t.Fatal(rows)
	}
	for i, s := range stages {
		r := rows[i].(map[string]any)
		if r["ApiName"] != s.APIName || r["MasterLabel"] != s.Label || r["SortOrder"] != float64(*s.SortOrder) || r["DefaultProbability"] != float64(*s.DefaultProbability) || r["IsClosed"] != s.IsClosed || r["IsWon"] != s.IsWon || r["ForecastCategoryName"] != s.ForecastCategoryName {
			t.Fatal(i, r, s)
		}
	}
	code, body = f.do("GET", "sobjects/OpportunityStage/describe", "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	d := body.(map[string]any)
	if d["createable"] != false || d["updateable"] != false || d["deletable"] != false || d["queryable"] != true {
		t.Fatal(d)
	}
}
