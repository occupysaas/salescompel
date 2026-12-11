package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func TestTreePlanning(t *testing.T) {
	snap := metadata.Snapshot{Objects: metadata.StandardObjects()}
	_, lookup, err := snap.ChildRelationship("Account", "Contacts")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"One", "Two", "Three", "Four", "Five", "Account"} {
		f := lookup
		f.Options.ChildRelationshipName = name + "Children"
		if name == "Account" {
			for i := range snap.Objects {
				if snap.Objects[i].Name == name {
					snap.Objects[i].Createable = true
					snap.Objects[i].Fields = append(slices.Clone(snap.Objects[i].Fields), f)
				}
			}
		} else {
			snap.Objects = append(snap.Objects, metadata.Object{Name: name, Fields: []metadata.Field{f}})
		}
	}
	admin := Principal{Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	node := func(typ, id, extra string) string {
		return fmt.Sprintf(`{"attributes":{"type":%q,"referenceId":%q}%s}`, typ, id, extra)
	}
	records := func(items ...string) string { return `{"records":[` + strings.Join(items, ",") + `]}` }
	rel := func(key, child string) string { return fmt.Sprintf(",%q:%s", key, records(child)) }
	a := node("Account", "a1", "")
	contact := node("Contact", "c1", `,"accountID":"ignored","LastName":"S"`)
	opp := node("Opportunity", "o1", "")
	flat, ids := []string{}, []string{}
	for i := range 201 {
		id := fmt.Sprintf("a%d", i)
		flat = append(flat, node("Account", id, ""))
		ids = append(ids, id)
	}
	five, six := "", ""
	for _, n := range []string{"One", "Two", "Three", "Four", "Five"} {
		five = six
		six += rel(n+"Children", node(n, n, ""))
	}
	depthFive, deep := "", a
	for i := range 5 {
		depthFive = deep
		deep = node("Account", fmt.Sprintf("p%d", i), rel("AccountChildren", deep))
	}
	for _, tc := range []struct {
		name, body, kind, code string
		ids                    []string
	}{
		{"nested two trees", `{"records":[{"attributes":{"type":"Account","referenceId":"a1"},"Name":"A","Contacts":{"records":[{"attributes":{"type":"Contact","referenceId":"c1"},"LastName":"S"}]}},{"attributes":{"type":"Account","referenceId":"a2"},"Name":"B","Opportunities":{"records":[{"attributes":{"type":"Opportunity","referenceId":"o1"},"Name":"O","StageName":"Prospecting","CloseDate":"2027-01-01"}]}}]}`, "ok", "", []string{"a1", "a2", "c1", "o1"}},
		{"relationship order", records(node("account", "a1", rel("Opportunities", opp)+rel("contacts", contact))), "ok", "", []string{"a1", "o1", "c1"}},
		{"root type mismatch", records(contact), "rest", "INVALID_INPUT", nil},
		{"missing referenceId", records(`{"attributes":{"type":"Account"}}`), "rest", "INVALID_INPUT", nil},
		{"long referenceId", records(node("Account", strings.Repeat("A", 81), "")), "ok", "", []string{strings.Repeat("A", 81)}},
		{"case-sensitive referenceIds", records(a, node("Account", "A1", "")), "ok", "", []string{"a1", "A1"}},
		{"underscore", records(node("Account", "_x", "")), "rest", "INVALID_INPUT", nil},
		{"hyphen", records(node("Account", "a-b", "")), "rest", "INVALID_INPUT", nil},
		{"duplicates before relationships", records(node("Account", "a1", rel("Nope", contact)), a), "tree", "DUPLICATE_VALUE", []string{"a1", "a1"}},
		{"unknown relationship", records(node("Account", "a1", rel("Nope", contact))), "tree", "INVALID_FIELD", []string{"a1"}},
		{"child type mismatch", records(node("Account", "a1", rel("Contacts", opp))), "tree", "INVALID_FIELD", []string{"o1"}},
		{"malformed relationship", records(node("Account", "a1", `,"Contacts":{"x":1}`)), "rest", "INVALID_INPUT", nil},
		{"empty records array", records(node("Account", "a1", rel("Contacts", ""))), "ok", "", []string{"a1"}},
		{"200 records", records(flat[:200]...), "ok", "", ids[:200]},
		{"201 records", records(flat...), "rest", "LIMIT_EXCEEDED", nil},
		{"missing type", records(`{"attributes":{"referenceId":"a1"}}`), "rest", "INVALID_INPUT", nil},
		{"wrong wrapper", `{"items":[]}`, "rest", "INVALID_INPUT", nil},
		{"records not array", `{"records":{}}`, "rest", "INVALID_INPUT", nil},
		{"attributes not object", records(`{"attributes":[]}`), "rest", "INVALID_INPUT", nil},
		{"five types", records(node("Account", "a1", five)), "ok", "", []string{"a1", "One", "Two", "Three", "Four"}},
		{"depth five", records(depthFive), "ok", "", []string{"p3", "p2", "p1", "p0", "a1"}},
		{"six types", records(node("Account", "a1", six)), "rest", "LIMIT_EXCEEDED", nil},
		{"depth six", records(deep), "rest", "LIMIT_EXCEEDED", nil},
		{"literal fields", records(`{"attributes":{"type":"account","referenceId":"a1","url":"ignore"},"Description":"@{x.id}","N":9007199254740993}`), "ok", "", []string{"a1"}},
		{"xml", "<records/>", "rest", "JSON_PARSER_ERROR", nil},
		{"trailing JSON", records(a) + "{}", "rest", "JSON_PARSER_ERROR", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roots, err := decodeTree(strings.NewReader(tc.body))
			var plan treePlan
			var failure *treeFailure
			if err == nil {
				plan, failure, err = planTree(snap, "Account", "v65.0", roots, admin)
			}
			if tc.kind == "rest" {
				var api *APIError
				if !errors.As(err, &api) || api.Code != tc.code || api.Status != 400 || failure != nil {
					t.Fatalf("failure=%+v err=%v", failure, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.kind == "tree" {
				if failure == nil || len(failure.Results) != len(tc.ids) {
					t.Fatalf("failure=%+v", failure)
				}
				for i, r := range failure.Results {
					if r.ReferenceID != tc.ids[i] || len(r.Errors) != 1 || r.Errors[0].StatusCode != tc.code || r.Errors[0].Fields == nil {
						t.Fatalf("result=%+v", r)
					}
				}
				return
			}
			if failure != nil || !plan.Req.AllOrNone || !slices.Equal(plan.RefIDs, tc.ids) || len(plan.Plans) != len(tc.ids) || len(plan.Req.CompositeRequest) != len(tc.ids) {
				t.Fatalf("plan=%+v failure=%+v", plan, failure)
			}
			for i, id := range tc.ids {
				sub, p := plan.Req.CompositeRequest[i], plan.Plans[i]
				typ, parent := "Account", ""
				if tc.name == "five types" && i > 0 {
					typ, parent = id, "r1"
				}
				if tc.name == "depth five" && i > 0 {
					parent = fmt.Sprintf("r%d", i)
				}
				switch id {
				case "c1":
					typ, parent = "Contact", "r1"
				case "o1":
					typ, parent = "Opportunity", "r1"
					if tc.name == "nested two trees" {
						parent = "r2"
					}
				}
				if !p.literal || p.route.kind != routeCreate || sub.Method != "POST" || sub.ReferenceID != fmt.Sprintf("r%d", i+1) || sub.URL != "/services/data/v65.0/sobjects/"+typ {
					t.Fatalf("sub=%+v plan=%+v", sub, p)
				}
				if parent == "" {
					if len(p.links) != 0 {
						t.Fatalf("root links=%v", p.links)
					}
				} else if len(p.links) != 1 || !reflect.DeepEqual(p.links["AccountId"], &reference{id: parent, steps: []refStep{{name: "id"}}}) {
					t.Fatalf("links=%v", p.links)
				}
				if _, present := sub.Body["accountID"]; present {
					t.Fatal("conflicting lookup retained")
				}
				if tc.name == "literal fields" && !reflect.DeepEqual(sub.Body, map[string]any{"Description": "@{x.id}", "N": json.Number("9007199254740993")}) {
					t.Fatalf("body=%v", sub.Body)
				}
			}
		})
	}
}

func TestTreeRootAccessBeforeValidation(t *testing.T) {
	snap := metadata.Snapshot{Objects: []metadata.Object{{Name: "Account", Createable: true}}}
	readOnly := Principal{Perms: policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Account": {Read: true}}})}
	for _, tc := range []struct {
		object string
		p      Principal
		status int
		code   string
	}{
		{"Missing", readOnly, 404, "NOT_FOUND"}, {"Account", Principal{}, 404, "NOT_FOUND"}, {"Account", readOnly, 403, "INSUFFICIENT_ACCESS"},
	} {
		_, failure, err := planTree(snap, tc.object, "v65.0", []treeNode{{Type: "Contact"}}, tc.p)
		var api *APIError
		if failure != nil || !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code {
			t.Errorf("object=%s failure=%+v err=%v", tc.object, failure, err)
		}
	}
}
