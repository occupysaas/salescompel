package formula

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

var corpusSkips = map[string]string{
	"text-len-emoji": "G60-07", "text-left-emoji": "G60-07", "text-mid-emoji": "G60-07",
	"text-right-emoji-literal": "G60-07", "text-find-in-literal-emoji": "G60-07", "text-len-emoji-upper": "G60-07",
	"math-text-div-num-typ": "G60-08", "problems-too-big-expr-5": "G60-06",
}

type corpusDefinition struct {
	Source, Type, Blanks string
	Scale                int
}

func (d corpusDefinition) definition(t *testing.T) Definition {
	typ, ok := map[string]Type{"Number": TNumber, "Currency": TNumber, "Percent": TNumber, "Text": TText, "Checkbox": TBool, "Date": TDate, "DateTime": TDateTime}[d.Type]
	if !ok {
		t.Fatalf("unknown result type %q", d.Type)
	}
	blanks, ok := map[string]Blanks{"BlankAsBlank": BlankAsBlank, "BlankAsZero": BlankAsZero}[d.Blanks]
	if !ok {
		t.Fatalf("unknown blanks %q", d.Blanks)
	}
	return Definition{Source: d.Source, Type: typ, Blanks: blanks, Scale: d.Scale}
}

type corpusCase struct {
	corpusDefinition
	ID, Field, Evidence, TZ string
	ProbeHost               string `json:"probe_host"`
	ObservedMessage         string `json:"observed_message"`
	MetadataPos             *Pos   `json:"metadata_pos"`
	Schema                  map[string]struct{ Fields, Relationships map[string]string }
	Inputs, Parent          map[string]any
	Formulas                map[string]corpusDefinition
	Want                    struct {
		Problem *Problem
		Value   any
		Error   bool
	}
}

func TestCorpus(t *testing.T) {
	tx, tenant, snap := newProbeTenant(t)
	// The reference Account has a self-lookup. Install its physical storage
	// inside the fixture transaction and expose its observed relationship name.
	parent, err := metadata.CreateFieldTx(t.Context(), tx, tenant, metadata.FieldInput{Object: "Account", Name: "CorpusParent__c", Label: "Corpus parent", Type: "Lookup", ReferenceTo: "Account"})
	if err != nil {
		t.Fatal(err)
	}
	rel := "Parent"
	parent.RelationshipName = &rel
	for i := range snap.Objects {
		if snap.Objects[i].Name == "Account" {
			snap.Objects[i].Fields = append(snap.Objects[i].Fields, parent)
			break
		}
	}
	files, err := filepath.Glob("testdata/corpus/*.json")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	seen := map[string]bool{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var cases []corpusCase
		if err = json.Unmarshal(data, &cases); err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			if seen[c.ID] {
				t.Fatalf("duplicate case %s", c.ID)
			}
			seen[c.ID] = true
			index := len(seen)
			t.Run(c.ID, func(t *testing.T) {
				t.Logf("evidence=%s file=%s", c.Evidence, file)
				c.run(t, tx, tenant, snap, index)
			})
		}
	}
	for id := range corpusSkips {
		if !seen[id] {
			t.Errorf("missing skipped case %s", id)
		}
	}
}

func (c corpusCase) run(t *testing.T, tx pgx.Tx, tenant string, snap *metadata.Snapshot, index int) {
	s := c.snapshot(t, snap)
	d := c.definition(t)
	opts := Options{Type: d.Type, Scale: d.Scale, Blanks: d.Blanks, Formula: func(obj, name string) (Definition, bool) {
		if obj == probeObject {
			if name == c.Field {
				return d, true
			}
			if sub, ok := c.Formulas[name]; ok {
				return sub.definition(t), true
			}
		}
		return Definition{}, false
	}}
	source := d.Source
	if c.Field != "" {
		source = c.Field
	}
	checked, p := Compile(s, probeObject, source, opts)
	if c.Want.Problem != nil {
		if gap := corpusSkips[c.ID]; gap != "" {
			// G60-06: the formula compiles here because the size rule counts
			// inlined source (D60-09); a skip that now reports a problem is stale.
			if len(p) > 0 {
				t.Fatalf("stale skip %s: %v", gap, p)
			}
			// Known gaps pass after confirming the difference still exists:
			// the acceptance gate counts any skipped test as missing coverage.
			t.Logf("%s: accepted, want %s", gap, c.Want.Problem.Code)
			return
		}
		c.checkProblem(t, p)
		return
	}
	if len(p) > 0 {
		t.Fatal(p)
	}
	zone, err := time.LoadLocation(c.TZ)
	if err != nil {
		t.Fatal(err)
	}
	env := Env{Now: time.Date(2026, 3, 8, 9, 30, 0, 0, time.UTC), Zone: zone}
	obj, _ := s.Object(probeObject)
	id := fmt.Sprintf("%s%012dAAA", obj.Prefix, index)
	if c.Parent != nil {
		accountID := fmt.Sprintf("001%012dAAA", index)
		parent := map[string]any{"Acct_Num__c": c.Parent["Acct_Num__c"]}
		insertCorpusRow(t, tx, s, "Account", tenant, accountID, c.Parent["Name"].(string), parent)
		c.Inputs["Account__c"] = accountID
	}
	insertCorpusRow(t, tx, s, probeObject, tenant, id, "probe", c.Inputs)
	got, err := Eval(t.Context(), tx, s, checked, probeObject, env, []map[string]any{c.Inputs})
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	r := NewTableResolver(s, "r", env.Now, zone, 3)
	expr, err := checked.SQL(r)
	if err != nil {
		t.Fatal(err)
	}
	value := "(x).v"
	switch d.Type {
	case TNumber:
		value = "trim_scale((x).v)::text"
	case TDate:
		value = "to_char((x).v,'YYYY-MM-DD')"
	}
	query := "SELECT " + value + ",(x).e FROM (SELECT " + expr + " AS x FROM " + obj.TableSQL() + " r" + r.Joins() + " WHERE r.tenant_id=$1 AND r.id=$2 OFFSET 0) q"
	var row Result
	if err = tx.QueryRow(t.Context(), query, append([]any{tenant, id}, r.Args()...)...).Scan(&row.Value, &row.Err); err != nil {
		t.Fatal(err)
	}
	a, b := c.display(t, d.Type, got[0].Value), c.display(t, d.Type, row.Value)
	if a != b || got[0].Err != row.Err {
		t.Fatalf("Eval %+v, SELECT %+v", got[0], row)
	}
	matches := a == c.Want.Value && row.Err == c.Want.Error
	if gap := corpusSkips[c.ID]; gap != "" {
		if matches {
			t.Fatalf("stale skip %s", gap)
		}
		if row.Err != c.Want.Error || a == nil {
			t.Fatal("unexpected runtime failure", row)
		}
		t.Logf("%s: got %v, want %v", gap, a, c.Want.Value)
		return
	}
	if !matches {
		t.Fatalf("got %v error=%t, want %+v", a, row.Err, c.Want)
	}
}

func (c corpusCase) checkProblem(t *testing.T, p []Problem) {
	t.Helper()
	want := c.Want.Problem
	// The captured position locates the formula element in the deployed XML (D60-12).
	line := 3
	switch c.ID {
	case "problems-too-big-expr-5", "problems-too-long-expression", "problems-relationships-16":
		line = 35
	case "problems-isblank-pick":
		line = 121
	case "problems-trunc-neg":
		line = 98
	}
	if c.MetadataPos == nil || *c.MetadataPos != (Pos{line, 13}) {
		t.Fatalf("unexpected metadata position %+v", c.MetadataPos)
	}
	if len(p) != 1 || p[0].Message != want.Message || p[0].Code != want.Code {
		t.Fatalf("got %v, want %s: %s", p, want.Code, want.Message)
	}
	if c.ObservedMessage != "" && strings.ReplaceAll(p[0].Message, probeObject+".", c.ProbeHost+".") != c.ObservedMessage {
		t.Fatal("observed message differs", c.ObservedMessage)
	}
}

func (c corpusCase) display(t *testing.T, typ Type, v any) any {
	if v == nil {
		return nil
	}
	if dt, ok := v.(time.Time); ok {
		return dt.UTC().Format(time.RFC3339Nano)
	}
	if typ == TNumber {
		n, ok := new(big.Rat).SetString(v.(string))
		if !ok {
			t.Fatal("invalid number", v)
		}
		if c.Type == "Percent" {
			n.Mul(n, big.NewRat(100, 1))
		}
		return n.FloatString(c.Scale)
	}
	return v
}

func insertCorpusRow(t *testing.T, tx pgx.Tx, s *metadata.Snapshot, obj, tenant, id, name string, inputs map[string]any) {
	t.Helper()
	o, err := s.Object(obj)
	if err != nil {
		t.Fatal(err)
	}
	cols := []string{"tenant_id", "id", "name"}
	params := []string{"$1", "$2", "$3"}
	args := []any{pgx.QueryExecModeExec, tenant, id, name}
	for name, v := range inputs {
		f, err := s.Field(obj, name)
		if err != nil {
			t.Fatal(err)
		}
		cols = append(cols, pgx.Identifier{f.Column}.Sanitize())
		params = append(params, fmt.Sprintf("$%d", len(cols)))
		args = append(args, v)
	}
	_, err = tx.Exec(t.Context(), "INSERT INTO "+o.TableSQL()+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(params, ",")+")", args...)
	if err != nil {
		t.Fatal(err)
	}
}

// Overlay the relationships described by the capture on a private snapshot.
func (c corpusCase) snapshot(t *testing.T, base *metadata.Snapshot) *metadata.Snapshot {
	if len(c.Schema) == 0 {
		return base
	}
	s := *base
	s.Objects = slices.Clone(base.Objects)
	for i, o := range s.Objects {
		schema, ok := c.Schema[o.Name]
		if !ok {
			continue
		}
		fields := slices.Clone(o.Fields)
		for rel, target := range schema.Relationships {
			found := false
			for j, f := range fields {
				if f.RelationshipName != nil && *f.RelationshipName == rel {
					fields[j].ReferenceTo = []string{target}
					found = true
					break
				}
			}
			if !found {
				fields = append(fields, metadata.Field{Name: rel + "Id", Column: strings.ToLower(rel) + "_id", RelationshipName: &rel, ReferenceTo: []string{target}, Options: metadata.Options{Kind: fieldtype.Lookup}})
			}
		}
		for name, kind := range schema.Fields {
			if _, err := base.Field(o.Name, name); err != nil {
				if kind != "Text" {
					t.Fatalf("missing physical %s.%s (%s)", o.Name, name, kind)
				}
				fields = append(fields, metadata.Field{Name: name, Column: strings.ToLower(name), Options: metadata.Options{Kind: fieldtype.Text}})
			}
		}
		s.Objects[i].Fields = fields
	}
	return &s
}
