package platform

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"regexp"
	"strconv"
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

type treeNode struct {
	Type, RefID string
	Fields      map[string]any
	Children    []treeChild
}
type treeChild struct {
	Relationship, Field string
	Nodes               []treeNode
}
type treePlan struct {
	Req    CompositeRequest
	Plans  []subPlan
	RefIDs []string
}
type treeFailure struct {
	Results []treeResult `json:"results"`
}
type treeResult struct {
	ReferenceID string      `json:"referenceId"`
	ID          string      `json:"id,omitempty"`
	Errors      []treeError `json:"errors,omitempty"`
}
type treeError struct {
	StatusCode string   `json:"statusCode"`
	Message    string   `json:"message"`
	Fields     []string `json:"fields"`
	// DuplicateResult is set on DUPLICATES_DETECTED.
	DuplicateResult any `json:"duplicateResult,omitempty"`
}

const treeRecordLimit = 200

var treeRefID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_]*$`)

func treeInvalid() error { return invalid("INVALID_INPUT", "Invalid tree request") }

func decodeTree(r io.Reader) ([]treeNode, error) {
	// Check syntax first so a malformed document consistently gets a parser error.
	var raw json.RawMessage
	d := json.NewDecoder(r)
	if d.Decode(&raw) != nil || d.Decode(&json.RawMessage{}) != io.EOF {
		return nil, compositeJSONError()
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !treeToken(d, json.Delim('{')) {
		return nil, treeInvalid()
	}
	return decodeTreeRecords(d)
}

func treeToken(d *json.Decoder, want any) bool {
	got, err := d.Token()
	return err == nil && got == want
}

// decodeTreeRecords consumes a records wrapper after its opening brace.
func decodeTreeRecords(d *json.Decoder) ([]treeNode, error) {
	if !treeToken(d, "records") || !treeToken(d, json.Delim('[')) {
		return nil, treeInvalid()
	}
	var nodes []treeNode
	for d.More() {
		node, err := decodeTreeNode(d)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	if !treeToken(d, json.Delim(']')) || !treeToken(d, json.Delim('}')) {
		return nil, treeInvalid()
	}
	return nodes, nil
}

func decodeTreeNode(d *json.Decoder) (treeNode, error) {
	n := treeNode{Fields: map[string]any{}}
	if !treeToken(d, json.Delim('{')) {
		return n, treeInvalid()
	}
	// Read members in wire order: sibling relationship order determines result order.
	for d.More() {
		// The body was validated as JSON, so the next object member starts with a string key.
		token, _ := d.Token()
		key := token.(string)
		if key == "attributes" {
			var raw json.RawMessage
			if err := d.Decode(&raw); err != nil {
				return n, treeInvalid()
			}
			var attrs map[string]any
			// Missing or ill-typed attributes are checked after root object access.
			_ = decodeExact(raw, &attrs)
			n.Type, _ = attrs["type"].(string)
			n.RefID, _ = attrs["referenceId"].(string)
			continue
		}
		v, err := d.Token()
		if err != nil {
			return n, treeInvalid()
		}
		switch v {
		case json.Delim('{'):
			children, err := decodeTreeRecords(d)
			if err != nil {
				return n, err
			}
			n.Children = append(n.Children, treeChild{Relationship: key, Nodes: children})
		case json.Delim('['):
			values := []any{}
			for d.More() {
				var value any
				if err := d.Decode(&value); err != nil {
					return n, treeInvalid()
				}
				values = append(values, value)
			}
			if !treeToken(d, json.Delim(']')) {
				return n, treeInvalid()
			}
			n.Fields[key] = values
		default:
			n.Fields[key] = v
		}
	}
	if !treeToken(d, json.Delim('}')) {
		return n, treeInvalid()
	}
	return n, nil
}

// treeEntry indexes a node and its parent in breadth-first creation order.
type treeEntry struct {
	node          *treeNode
	parent, level int
	link          *treeChild
}

func treeEntries(roots []treeNode) []treeEntry {
	var entries []treeEntry
	for i := range roots {
		entries = append(entries, treeEntry{node: &roots[i], parent: -1, level: 1})
	}
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		for j := range entry.node.Children {
			link := &entry.node.Children[j]
			for k := range link.Nodes {
				entries = append(entries, treeEntry{&link.Nodes[k], i, entry.level + 1, link})
			}
		}
	}
	return entries
}

func treeProblem(id, code, message string) treeResult {
	return treeResult{ReferenceID: id, Errors: []treeError{{StatusCode: code, Message: message, Fields: []string{}}}}
}

func planTree(snap metadata.Snapshot, object, version string, roots []treeNode, p Principal) (treePlan, *treeFailure, error) {
	var plan treePlan
	root, err := snap.Object(object)
	if err != nil || !records.Readable(p, root.Name) {
		return plan, nil, problem(404, "NOT_FOUND", "Object not found")
	}
	p.Catalog = &snap
	desc, err := records.Describe(p, root.Name)
	if err != nil {
		return plan, nil, err
	}
	if !desc.Createable {
		return plan, nil, problem(403, "INSUFFICIENT_ACCESS", "Insufficient access")
	}
	for i := range roots {
		if !strings.EqualFold(roots[i].Type, root.Name) {
			return plan, nil, invalid("INVALID_INPUT", "Root type must match the URI object")
		}
	}
	entries := treeEntries(roots)
	counts := map[string]int{}
	for _, e := range entries {
		if e.node.Type == "" || !treeRefID.MatchString(e.node.RefID) {
			return plan, nil, invalid("INVALID_INPUT", "Invalid record type or referenceId")
		}
		counts[e.node.RefID]++
	}
	var duplicates treeFailure
	for _, e := range entries {
		if counts[e.node.RefID] > 1 {
			duplicates.Results = append(duplicates.Results, treeProblem(e.node.RefID, "DUPLICATE_VALUE", "Duplicate referenceId"))
		}
	}
	if len(duplicates.Results) > 0 {
		return plan, &duplicates, nil
	}

	types := map[string]bool{root.Name: true}
	for _, e := range entries {
		if e.link == nil {
			e.node.Type = root.Name
		}
		for i := range e.node.Children {
			link := &e.node.Children[i]
			obj, field, err := snap.ChildRelationship(e.node.Type, link.Relationship)
			if err != nil {
				return plan, &treeFailure{[]treeResult{treeProblem(e.node.RefID, "INVALID_FIELD", "Unknown child relationship")}}, nil
			}
			link.Field = field.Name
			for j := range link.Nodes {
				child := &link.Nodes[j]
				if !strings.EqualFold(child.Type, obj.Name) {
					return plan, &treeFailure{[]treeResult{treeProblem(child.RefID, "INVALID_FIELD", "Child type does not match relationship")}}, nil
				}
				child.Type = obj.Name
				types[obj.Name] = true
			}
		}
	}
	switch {
	case len(entries) > treeRecordLimit:
		return plan, nil, invalid("LIMIT_EXCEEDED", "Tree exceeds 200 records")
	case len(types) > 5:
		return plan, nil, invalid("LIMIT_EXCEEDED", "Tree exceeds five record types")
	case len(entries) > 0 && entries[len(entries)-1].level > 5:
		return plan, nil, invalid("LIMIT_EXCEEDED", "Tree exceeds five levels")
	}

	plan.Req.AllOrNone = true
	for i, e := range entries {
		sub := CompositeSubrequest{Method: "POST", URL: "/services/data/" + version + "/sobjects/" + e.node.Type, ReferenceID: "r" + strconv.Itoa(i+1), Body: e.node.Fields}
		route, ok := parseSubrequestURL(sub.Method, sub.URL)
		if !ok || route.kind != routeCreate {
			return treePlan{}, nil, treeInvalid()
		}
		sp := subPlan{route: route, literal: true}
		if e.link != nil {
			field := e.link.Field
			// A caller may spell the lookup in any case. Only the injected value survives.
			sub.Body = maps.Clone(sub.Body)
			for key := range sub.Body {
				if strings.EqualFold(key, field) {
					delete(sub.Body, key)
				}
			}
			ref := &reference{id: plan.Req.CompositeRequest[e.parent].ReferenceID, steps: []refStep{{name: "id"}}}
			sp.links = map[string]*reference{field: ref}
			sp.refs = []*reference{ref}
		}
		plan.Req.CompositeRequest = append(plan.Req.CompositeRequest, sub)
		plan.Plans = append(plan.Plans, sp)
		plan.RefIDs = append(plan.RefIDs, e.node.RefID)
	}
	return plan, nil, nil
}
