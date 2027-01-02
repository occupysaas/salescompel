package workflow_test

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/workflow"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/Opportunity.workflow")
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func parsed(t *testing.T) workflow.Set {
	t.Helper()
	s, e := workflow.Parse("Opportunity", fixture(t))
	if e != nil {
		t.Fatal(e)
	}
	return s
}

func TestWorkflowParse(t *testing.T) {
	s := parsed(t)
	r := s.Rules[0]
	if r.Criteria[0].Field != "Opportunity.Name" || r.Active || !r.DeclaredActive || r.Timed[0].Offset != -2 || r.Timed[1].Unit != "Hours" || !s.Updates["Next"].Reevaluate || s.Tasks["Call"].DueOffset != -2 || len(s.Others) != 6 || s.Others["FlowAutomation:RunFlow"].Type != "FlowAutomation" {
		t.Fatal(s)
	}
	for _, op := range []string{"Formula", "LookupValue", "Null", "NextValue", "PreviousValue"} {
		b := strings.Replace(string(fixture(t)), ">Literal<", ">"+op+"<", 1)
		x, e := workflow.Parse("Opportunity", []byte(b))
		if e != nil || x.Updates["Next"].Operation != op {
			t.Fatal(op, e)
		}
	}
}

func TestWorkflowParseRefusals(t *testing.T) {
	file := string(fixture(t))
	for name, content := range map[string]string{
		"two roots":         "<Workflow/><Workflow/>",
		"text outside root": "text<Workflow/>",
		"duplicate rule":    strings.Replace(file, "</Workflow>", "<rules><fullName>Follow up</fullName></rules></Workflow>", 1),
		"duplicate task":    strings.Replace(file, "</Workflow>", "<tasks><fullName>CALL</fullName></tasks></Workflow>", 1),
		"duplicate update":  strings.Replace(file, "</Workflow>", "<fieldUpdates><fullName>next</fullName></fieldUpdates></Workflow>", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := workflow.Parse("Opportunity", []byte(content)); err == nil {
				t.Fatal("accepted invalid file")
			}
		})
	}
}

func db(t *testing.T) pgx.Tx {
	t.Helper()
	ctx := t.Context()
	p, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	check(t, e)
	t.Cleanup(p.Close)
	check(t, migration.Up(ctx, p))
	tx, e := p.Begin(ctx)
	check(t, e)
	t.Cleanup(func() { tx.Rollback(ctx) })
	_, e = tx.Exec(ctx, "insert into tenants(id) values('wf-test'); select set_config('salescompel.tenant_id','wf-test',true);insert into sc_setup.revisions values('wf-test',1);insert into sc_catalog.revisions(tenant_id,revision) values('wf-test',1)")
	check(t, e)
	return tx
}

func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func merge(t *testing.T, tx pgx.Tx, s workflow.Set) workflow.Set {
	t.Helper()
	check(t, workflow.Merge(t.Context(), tx, s, "actor"))
	x, e := workflow.Load(t.Context(), tx, s.Object)
	check(t, e)
	return x
}

func TestWorkflowMergeKeepsOthers(t *testing.T) {
	tx := db(t)
	s := parsed(t)
	x := merge(t, tx, s)
	check(t, workflow.SetActive(t.Context(), tx, x.Rules[0].ID, true))
	s.Updates = map[string]workflow.FieldUpdate{"New": {Name: "New"}}
	r := s.Rules[0]
	r.Name = "Another"
	s.Rules = []workflow.Rule{r}
	x = merge(t, tx, s)
	if len(x.Updates) != 4 || !x.Rules[0].Active || x.Rules[2].Position != 2 {
		t.Fatal(x)
	}
	s.Rules = []workflow.Rule{{Name: "Zebra"}, x.Rules[2], {Name: "Apple"}, x.Rules[1], x.Rules[0]}
	x = merge(t, tx, s)
	for i, want := range []string{"Follow up", "Formula rule", "Another", "Zebra", "Apple"} {
		if x.Rules[i].Name != want || x.Rules[i].Position != i || x.Rules[i].Active {
			t.Fatalf("position %d: got %+v, want %s inactive", i, x.Rules[i], want)
		}
	}
}

func mixedFile(t *testing.T) []byte {
	return []byte(strings.NewReplacer("<name>Next", "<name>nEXT", "<name>Call", "<name>cALL", "<name>RunFlow", "<name>runflow").Replace(string(fixture(t))))
}

func TestWorkflowReferenceNames(t *testing.T) {
	s, err := workflow.Parse("Opportunity", mixedFile(t))
	check(t, err)
	if s.Rules[0].Actions[0].Name != "Next" || s.Rules[0].Timed[0].Actions[0].Name != "Call" || s.Rules[1].Actions[0].Name != "RunFlow" {
		t.Errorf("parsed references: %+v", s.Rules)
	}
	tx := db(t)
	s.Rules[0].Actions[0].Name = "next"
	x := merge(t, tx, s)
	if x.Rules[0].Actions[0].Name != "Next" {
		t.Errorf("merged reference: %+v", x.Rules[0].Actions)
	}
	x = merge(t, tx, workflow.Set{Object: s.Object, Tasks: map[string]workflow.Task{"CALL": {Name: "CALL"}}})
	if x.Rules[0].Timed[0].Actions[0].Name != "CALL" {
		t.Errorf("omitted rule reference: %+v", x.Rules[0].Timed[0].Actions)
	}
}

func TestWorkflowMergeKeepsIDs(t *testing.T) {
	tx := db(t)
	s := parsed(t)
	r := merge(t, tx, s).Rules[0]
	s.Rules[0].Timed[1].Offset++
	ctx := t.Context()
	for i, tr := range r.Timed {
		_, e := tx.Exec(ctx, `insert into sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at) values('wf-test',$1,'workflow',$2,'',$3,'record','actor',now())`, tr.ID, r.ID, tr.ID)
		check(t, e)
		if i == 0 {
			_, e = tx.Exec(ctx, `insert into sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at) values('wf-test','other','path',$1,'',$2,'record','actor',now())`, r.ID, tr.ID)
			check(t, e)
		}
	}
	next := merge(t, tx, s).Rules[0]
	count := func(want int) {
		var n int
		check(t, tx.QueryRow(ctx, `select count(*) from sc_flow.scheduled_items where tenant_id='wf-test' and kind='workflow' and path_name=$1`, r.Timed[0].ID).Scan(&n))
		if n != want {
			t.Fatal("surviving timer items", n)
		}
	}
	count(1)
	var stale int
	check(t, tx.QueryRow(ctx, `select count(*) from sc_flow.scheduled_items where tenant_id='wf-test' and path_name=$1`, r.Timed[1].ID).Scan(&stale))
	if stale != 0 {
		t.Fatal("stale timer item")
	}
	check(t, workflow.Remove(ctx, tx, s.Object, "WorkflowRule", r.Name))
	count(0)
	var unrelated bool
	check(t, tx.QueryRow(ctx, `select exists(select from sc_flow.scheduled_items where tenant_id='wf-test' and id='other')`).Scan(&unrelated))
	if !unrelated {
		t.Fatal("unrelated item removed")
	}
	if next.ID != r.ID || next.Timed[0].ID != r.Timed[0].ID || next.Timed[1].ID == r.Timed[1].ID {
		t.Fatal(next)
	}
}

func TestWorkflowRemoveInUse(t *testing.T) {
	tx := db(t)
	s := parsed(t)
	merge(t, tx, s)
	for k, n := range map[string]string{"WorkflowTask": "Call", "WorkflowFieldUpdate": "Next"} {
		if e := workflow.Remove(t.Context(), tx, s.Object, k, n); !errors.Is(e, workflow.ErrInUse) {
			t.Fatal(k, e)
		}
	}
	check(t, workflow.Remove(t.Context(), tx, s.Object, "WorkflowRule", "Follow up"))
	check(t, workflow.Remove(t.Context(), tx, s.Object, "WorkflowTask", "Call"))
}

func TestWorkflowCatalogFlag(t *testing.T) {
	tx := db(t)
	ctx := t.Context()
	_, e := tx.Exec(ctx, "insert into sc_catalog.settings(tenant_id) values('wf-test'); insert into sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix) values('wf','wf-test','Opportunity','Opportunity','Opportunities',true,'public','opportunities','006')")
	check(t, e)
	s, e := workflow.Parse("Opportunity", []byte(strings.Replace(string(fixture(t)), "<outboundMessages><fullName>Mail</fullName>",
		"<outboundMessages><fullName>Mail</fullName><name>Sent</name><fields>Id</fields><fields>Name</fields>", 1)))
	check(t, e)
	sent := workflow.OutboundMessage{Name: "Mail", Label: "Sent", Fields: []string{"Id", "Name"}}
	rev := int64(1)
	flag := func(want bool) {
		snap, e := metadata.Load(ctx, tx, "wf-test")
		check(t, e)
		o, e := snap.Object(s.Object)
		check(t, e)
		if o.HasWorkflow != want || snap.Revision <= rev {
			t.Fatal(o.HasWorkflow, snap.Revision)
		}
		var setupRev int64
		check(t, tx.QueryRow(ctx, "SELECT revision FROM sc_setup.revisions WHERE tenant_id='wf-test'").Scan(&setupRev))
		if setupRev != snap.Revision {
			t.Fatal(setupRev, snap.Revision)
		}
		loaded, e := workflow.Load(ctx, tx, s.Object)
		check(t, e)
		cached, e := workflow.Cached(ctx, tx, &snap, s.Object)
		check(t, e)
		for name, got := range map[string]workflow.Set{"loaded": loaded, "cached": *cached} {
			if len(got.Messages) != 1 || !reflect.DeepEqual(got.Messages["Mail"], sent) {
				t.Fatalf("%s messages: %+v", name, got.Messages)
			}
		}
		cached.Rules[0].Name = "mutated"
		cached.Updates["Next"] = workflow.FieldUpdate{}
		cached.Messages["Mail"].Fields[0] = "mutated"
		delete(cached.Messages, "Mail")
		again, e := workflow.Cached(ctx, tx, &snap, s.Object)
		check(t, e)
		if !reflect.DeepEqual(again.Messages["Mail"], sent) {
			t.Fatalf("modified shared message: %+v", again.Messages)
		}
		if again.Rules[0].Name != "Follow up" || again.Updates["Next"].Name != "Next" {
			t.Fatal("modified shared cache entry")
		}
		rev = snap.Revision
	}
	merge(t, tx, s)
	flag(true)
	s.Rules[0].Timed = nil
	x := merge(t, tx, s)
	flag(false)
	check(t, workflow.SetActive(ctx, tx, x.Rules[0].ID, true))
	flag(true)
}

func TestWorkflowBackfill(t *testing.T) {
	tx := db(t)
	ctx := t.Context()
	files := map[string][]byte{
		"Opportunity": []byte(strings.ReplaceAll(string(mixedFile(t)), ">true<", "> \t\ntrue\r<")),
		"Case":        []byte("\ufeff" + `<?xml version="1.0" encoding="UTF-8"?><Workflow><rules><fullName>Compare</fullName><criteriaItems><field>Case.OwnerId</field><operation>equals</operation><valueField>Case.CreatedById</valueField></criteriaItems><triggerType>onCreateOnly</triggerType></rules></Workflow>`),
		"BrokenXML":   {0xff},
		"MissingRef":  []byte(strings.Replace(string(fixture(t)), "<name>Call</name>", "<name>Absent</name>", 1)),
	}
	for i, obj := range []string{"Case", "Opportunity", "BrokenXML", "MissingRef"} {
		_, err := tx.Exec(ctx, `insert into sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix)
        values($1,'wf-test',$1,$1,$1,true,'public',$1,$2)`, obj, fmt.Sprintf("%03d", i))
		check(t, err)
	}
	for obj, content := range files {
		_, e := tx.Exec(ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
 VALUES('wf-test','Workflow',$1,$1,$2,'hash','actor')`, obj, content)
		check(t, e)
	}
	b, e := os.ReadFile("../migration/migrations/0037_workflow_rules.sql")
	check(t, e)
	_, part, ok := strings.Cut(string(b), "-- Backfill stored Workflow files.\n")
	if !ok {
		t.Fatal("missing backfill")
	}
	_, e = tx.Exec(ctx, part)
	check(t, e)
	_, e = tx.Exec(ctx, "select set_config('salescompel.tenant_id','wf-test',true)")
	check(t, e)
	for _, obj := range []string{"BrokenXML", "MissingRef"} {
		bad, e := workflow.Load(ctx, tx, obj)
		check(t, e)
		if len(bad.Rules)+len(bad.Updates)+len(bad.Tasks)+len(bad.Others) != 0 {
			t.Fatalf("partial backfill for %s: %+v", obj, bad)
		}
	}
	for _, obj := range []string{"Case", "Opportunity"} {
		_, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','wf-test',true)")
		check(t, e)
		x, e := workflow.Load(ctx, tx, obj)
		check(t, e)
		_, e = tx.Exec(ctx, "INSERT INTO tenants(id) VALUES('wf-fresh') ON CONFLICT DO NOTHING; SELECT set_config('salescompel.tenant_id','wf-fresh',true)")
		check(t, e)
		s, e := workflow.Parse(obj, files[obj])
		check(t, e)
		y := merge(t, tx, s)
		for _, z := range []*workflow.Set{&x, &y} {
			for i := range z.Rules {
				r := &z.Rules[i]
				r.ID = ""
				for j := range r.Timed {
					r.Timed[j].ID = ""
				}
			}
		}
		if !reflect.DeepEqual(x, y) {
			t.Fatalf("%s backfill %+v != fresh %+v", obj, x, y)
		}
	}
}

func TestWorkflowMergeRefusesMissingAction(t *testing.T) {
	tx := db(t)
	for _, name := range []string{"Next", "Call"} {
		content := strings.Replace(string(fixture(t)), "<name>"+name+"</name>", "<name>Absent</name>", 1)
		set, err := workflow.Parse("Opportunity", []byte(content))
		check(t, err)
		if err = workflow.Merge(t.Context(), tx, set, "actor"); err == nil {
			t.Fatal("merged missing action", name)
		}
	}
}
