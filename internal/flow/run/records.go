package run

import (
	"errors"
	"maps"
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/soql"
	"slices"
)

func (r *runner) record(g group, original map[string]any) {
	n := g.node
	op := n.Record
	obj, err := r.auto.Object(op.Object)
	if err != nil {
		r.recordError(g, err)
		return
	}
	fields := map[string]metadata.Field{}
	for _, f := range obj.Fields {
		fields[f.Name] = f
	}
	for _, a := range append(append([]flow.FieldAssign{}, op.Assignments...), op.OutputAssignments...) {
		if _, ok := fields[a.Field]; !ok {
			r.recordError(g, &records.APIError{Status: 400, Code: "INVALID_FIELD", Message: "Field is unavailable: " + a.Field})
			return
		}
	}
	// Automatic subflow outputs acquire their type only at run time.
	for _, f := range op.Filters {
		if !r.g.Deferred[f.Value.Ref] {
			continue
		}
		typ := value.FieldType(fields[f.Field])
		live := g.members[:0]
		for _, i := range g.members {
			if v, stored := i.values[f.Value.Ref]; stored && !typ.CanCompare(f.Operator, v.Type()) {
				i.fail("UNKNOWN_EXCEPTION", f.Operator+" cannot compare "+f.Field+" with "+f.Value.Ref)
				continue
			}
			live = append(live, i)
		}
		g.members = live
	}
	if len(g.members) == 0 {
		return
	}
	eval := r.evaluate(g.members)
	key := ""
	if r.triggerKey != "" {
		key = r.triggerKey + "#" + n.Name
	}
	var matches []soql.Result
	filtered := op.Op != "create" && op.Input == ""
	if filtered {
		d := 1
		if op.Op == "lookup" {
			d = 0
		}
		if key != "" {
			if !r.reservationOK(g, r.auto.ReserveOnce(key, 1, d, 0)) {
				return
			}
		} else if !r.reserve(g, 1, d, 0) {
			return
		}
		texts := r.queryTexts(g, eval, obj)
		if r.err != nil || r.limited {
			return
		}
		if key != "" {
			matches, err = r.auto.QueryGroupOnce(r.ctx, r.mode, key, texts)
		} else {
			matches, err = r.auto.QueryGroup(r.ctx, r.mode, texts)
		}
		if err != nil {
			r.recordError(g, err)
			return
		}
	}
	if op.Op == "lookup" {
		for j, i := range g.members {
			r.lookup(n, i, matches[j].Records, fields)
			if r.limited {
				return
			}
		}
		return
	}
	r.write(g, eval, obj, fields, matches, key, original)
}
func (r *runner) lookup(n *flow.Node, i *interview, rows []map[string]any, fields map[string]metadata.Field) {
	op := n.Record
	i.next = n.Next
	for _, a := range op.OutputAssignments {
		if len(rows) == 0 && !op.NullIfNone {
			continue
		}
		var raw any
		if len(rows) > 0 {
			raw = rows[0][a.Field]
		}
		v, err := value.FromField(fields[a.Field], raw)
		if err != nil {
			i.fail("UNKNOWN_EXCEPTION", err.Error())
			return
		}
		r.set(i, a.Target, v)
	}
	target := op.Output
	if op.OutputAuto {
		target = n.Name
	}
	if target == "" {
		return
	}
	typ := r.g.Resources[target].Type
	if len(rows) == 0 && op.First {
		if op.NullIfNone || op.OutputAuto {
			r.set(i, target, value.Null(typ))
		}
		return
	}
	items := make([]value.Value, 0, len(rows))
	for _, row := range rows {
		delete(row, "attributes")
		items = append(items, value.Rec(op.Object, row))
	}
	if op.First {
		r.set(i, target, items[0])
	} else {
		r.set(i, target, value.List(typ, items))
	}
}

func (r *runner) write(g group, e *evaluation, obj metadata.Object, fields map[string]metadata.Field, matches []soql.Result, key string, original map[string]any) {
	n, op := g.node, g.node.Record
	var refs []value.Value
	if op.Input != "" {
		refs = e.ref(op.Input)
	}
	assignments := make([][]value.Value, len(op.Assignments))
	for k, a := range op.Assignments {
		assignments[k] = e.operand(a.Value)
	}
	if r.err != nil || r.limited {
		return
	}
	var rows []records.BatchRow
	var owners []int
	var indexes []int
	for j, i := range g.members {
		if i.done() {
			continue
		}
		i.next = n.Next
		if r.scheduled != nil {
			original = r.scheduled[i.index]
		}
		var batch []records.BatchRow
		selfUpdate := r.g.Trigger != nil && r.g.Trigger.AfterSave && op.Op == "update" && op.Input == "$Record"
		if op.Input != "" && !(selfUpdate && len(op.Assignments) > 0) {
			v := refs[j]
			count := 1
			if v.Type().Collection {
				count = v.Len()
			}
			for k := 0; k < count; k++ {
				item := v
				if v.Type().Collection {
					item = v.Item(k)
				}
				data, _ := item.Wire(item.Type()).(map[string]any)
				id, _ := data["Id"].(string)
				delete(data, "Id")
				if selfUpdate {
					id, _ = original["Id"].(string)
					changedRecordFields(data, original, fields)
					if len(data) == 0 {
						continue // nothing changed: no DML, no charge
					}
				} else {
					writable(op.Op, data, fields)
				}
				if op.Op != "create" && id == "" {
					r.fault(n, i, "MISSING_ARGUMENT", "The record ID is required.")
					batch = nil
					break
				}
				if op.Op == "create" {
					id = ""
				}
				batch = append(batch, records.BatchRow{ID: id, Data: data})
			}
		} else {
			data := map[string]any{}
			failed := false
			for k, a := range op.Assignments {
				v := assignments[k][j]
				f := fields[a.Field]
				if r.missingOutput(i, a.Value.Ref) {
					v = value.Null(value.FieldType(f))
				}
				if r.g.Deferred[a.Value.Ref] && !value.FieldType(f).CanAssign("Assign", v.Type()) {
					i.fail("UNKNOWN_EXCEPTION", "Cannot assign "+a.Value.Ref+" to "+a.Field)
					failed = true
					break
				}
				converted, err := value.Assign("Assign", value.Null(value.FieldType(f)), v)
				if err != nil {
					r.fault(n, i, "UNKNOWN_EXCEPTION", err.Error())
					failed = true
					break
				}
				data[a.Field] = converted.Field(f)
			}
			if failed {
				continue
			}
			if op.Op == "create" {
				batch = append(batch, records.BatchRow{Data: data})
			} else if selfUpdate {
				id, _ := original["Id"].(string)
				if id == "" {
					r.fault(n, i, "MISSING_ARGUMENT", "The record ID is required.")
					continue
				}
				batch = append(batch, records.BatchRow{ID: id, Data: data})
			} else {
				for _, row := range matches[j].Records {
					id := row["Id"].(string)
					batch = append(batch, records.BatchRow{ID: id, Data: data})
				}
			}
		}
		for range batch {
			owners = append(owners, i.index)
			indexes = append(indexes, j)
		}
		rows = append(rows, batch...)
	}
	if len(rows) == 0 {
		return
	}
	if key != "" {
		if !r.reservationOK(g, r.auto.ReserveOnce(key, 0, 1, len(rows))) {
			return
		}
	} else if !r.reserve(g, 0, 1, len(rows)) {
		return
	}
	// Nested trigger writes belong to the outer save's current row.
	if key != "" {
		owners = nil
	}
	ctx := records.WithBatchOwners(r.ctx, owners)
	var results []records.BatchResult
	var err error
	if op.Op == "delete" {
		ids := make([]string, len(rows))
		for j, row := range rows {
			ids[j] = row.ID
		}
		if key != "" {
			results, err = r.auto.DeleteBatchOnce(ctx, r.mode, key, op.Object, ids)
		} else {
			results, err = r.auto.DeleteBatch(ctx, r.mode, op.Object, ids)
		}
	} else if key != "" {
		results, err = r.auto.SaveBatchOnce(ctx, r.mode, key, op.Object, rows)
	} else {
		results, err = r.auto.SaveBatch(ctx, r.mode, op.Object, rows)
	}
	if err != nil {
		r.recordError(g, err)
		return
	}
	created := map[int][]string{}
	faulted := map[int]bool{}
	for k, res := range results {
		j := indexes[k]
		i := g.members[j]
		if i.done() || faulted[j] {
			continue
		}
		if res.Err != nil {
			var api *records.APIError
			if !errors.As(res.Err, &api) || api.Status >= 500 {
				r.err = res.Err
				return
			}
			message := rowMessage(n, api, rows[k].Data, obj)
			if r.scheduled == nil && r.g.Trigger != nil && r.g.Trigger.AfterSave && n.Fault == "" {
				r.err = &FlowError{Code: api.Code, Message: message, Element: i.element, ElementKind: i.elementKind}
				return
			}
			r.fault(n, i, api.Code, message)
			faulted[j] = true
			continue
		}
		if op.IDTo != "" {
			r.set(i, op.IDTo, value.Text(res.ID))
		}
		if op.Input != "" && op.Op == "create" {
			created[j] = append(created[j], res.ID)
		}
		if r.limited {
			return
		}
	}
	// Created records get their new Ids, item by item.
	for _, j := range slices.Sorted(maps.Keys(created)) {
		if i := g.members[j]; !i.done() && !faulted[j] {
			r.set(i, op.Input, withIDs(refs[j], created[j], op.Object))
		}
		if r.limited {
			return
		}
	}
}

func withIDs(v value.Value, ids []string, object string) value.Value {
	one := func(item value.Value, id string) value.Value {
		data, _ := item.Wire(item.Type()).(map[string]any)
		if data == nil {
			data = map[string]any{}
		}
		data["Id"] = id
		return value.Rec(object, data)
	}
	if !v.Type().Collection {
		return one(v, ids[0])
	}
	items := make([]value.Value, v.Len())
	for k := range items {
		items[k] = one(v.Item(k), ids[k])
	}
	return value.List(v.Type(), items)
}

// writable keeps the fields a record variable may send for op. Values read
// with the record (Id, audit fields, formulas) are not written back.
func writable(op string, data map[string]any, fields map[string]metadata.Field) {
	for name := range data {
		f, known := fields[name]
		if !known {
			if name == "attributes" {
				delete(data, name)
			}
			continue
		}
		if op == "create" && !f.Createable || op != "create" && !f.Updateable {
			delete(data, name)
		}
	}
}
