package run

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
)

func (r *runner) logic(g group) {
	n, m := g.node, g.members
	switch n.Kind {
	case "assignments":
		eval := r.evaluate(m)
		for _, a := range n.Assign {
			left := eval.ref(a.Target)
			right := eval.operand(a.Value)
			for j, i := range m {
				if i.done() {
					continue
				}
				operand := right[j]
				if r.missingOutput(i, a.Value.Ref) {
					operand = assignmentNull(a.Operator, left[j].Type())
				}
				if r.g.Deferred[a.Value.Ref] && !left[j].Type().CanAssign(a.Operator, operand.Type()) {
					i.fail("UNKNOWN_EXCEPTION", a.Operator+" cannot use the value of "+a.Value.Ref)
					continue
				}
				reserved := value.MembershipWork(a.Operator, left[j], operand)
				if !r.walk(i, reserved) {
					return
				}
				var walked value.ItemsWalked
				target := left[j]
				if _, apex := r.g.ApexRefs[a.Target]; apex && target.Type().Collection && a.Operator != "Assign" {
					// A field of an Apex-defined value shares its storage with every
					// copy of that value: change a copy of the collection, not it.
					owned, err := walked.AssignOwned("Assign", value.Null(target.Type()), target)
					if err != nil {
						i.fail("UNKNOWN_EXCEPTION", err.Error())
						continue
					}
					target = owned
				}
				v, err := walked.AssignOwned(a.Operator, target, operand)
				if !r.walk(i, walked-reserved) {
					return
				}
				if err != nil {
					i.fail("UNKNOWN_EXCEPTION", err.Error())
					continue
				}
				r.set(i, a.Target, v)
				if r.limited {
					return
				}
			}
			eval.forget(a.Target)
		}
		for _, i := range m {
			i.next = n.Next
		}
	case "decisions":
		for _, i := range m {
			i.next = n.DefaultNext
			// A decision keeps only the name of its most recent outcome.
			if _, taken := i.values[n.Name]; taken && r.g.IsProcess() {
				r.store(i, n.Name, value.Text(""))
			}
		}
		related := relatedRows{} // the rules are one element
		for _, rule := range n.Rules {
			if len(m) == 0 {
				break
			}
			eval := r.evaluate(m)
			eval.related = related
			conditions := make([][]bool, len(m))
			for _, cond := range rule.Conditions {
				if cond.Operator == "WasVisited" || cond.Operator == "WasSelected" {
					for j, expected := range eval.operand(cond.Right) {
						s := m[j].screenState
						var yes bool
						if cond.Operator == "WasVisited" {
							yes = s.wasVisited(cond.Left)
						} else {
							yes = s.wasSelected(r.g, cond.Left)
						}
						conditions[j] = append(conditions[j], expected.Param() == yes)
					}
					continue
				}
				l := eval.ref(cond.Left)
				v := eval.operand(cond.Right)
				var prior, records []value.Value
				if cond.Operator == "IsChanged" {
					prior = eval.ref("$Record__Prior." + strings.TrimPrefix(cond.Left, "$Record."))
					records = eval.ref("$Record__Prior")
				}
				for j, i := range m {
					var walked value.ItemsWalked
					var ok bool
					var err error
					lhs, rhs := l[j], v[j]
					if r.missingOutput(i, cond.Left) {
						lhs = comparisonNull(cond.Operator, rhs.Type(), true)
					}
					if r.missingOutput(i, cond.Right.Ref) {
						rhs = comparisonNull(cond.Operator, lhs.Type(), false)
					}
					if prior == nil && (r.g.Deferred[cond.Left] || r.g.Deferred[cond.Right.Ref]) && !lhs.Type().CanCompare(cond.Operator, rhs.Type()) {
						i.fail("UNKNOWN_EXCEPTION", cond.Operator+" cannot compare these value types")
						continue
					}
					if prior != nil {
						ok, err = walked.IsChanged(l[j], prior[j], v[j], records[j].IsNull())
					} else {
						ok, err = walked.Compare(cond.Operator, lhs, rhs)
					}
					if !r.walk(i, walked) {
						return
					}
					if err != nil {
						i.fail("UNKNOWN_EXCEPTION", err.Error())
					}
					conditions[j] = append(conditions[j], ok)
				}
			}
			var pending []*interview
			for j, i := range m {
				if i.done() {
					continue
				}
				if matches(rule.ConditionLogic, conditions[j]) {
					i.next = rule.Next
					if res := r.g.Resources[rule.Name]; res != nil && res.Kind == flow.Outcome {
						r.store(i, n.Name, value.Text(rule.Name))
						if r.limited {
							return
						}
					}
				} else {
					pending = append(pending, i)
				}
			}
			m = pending
		}
	case "waits":
		// The events belong to the scheduler, so the interview ends here.
		for _, i := range m {
			i.wait, i.next = n.Wait, ""
		}
	case "loops":
		l := n.Loop
		items := r.read(m, flow.Operand{Ref: l.CollectionReference})
		for j, i := range m {
			if !items[j].Type().Collection && !r.missingOutput(i, l.CollectionReference) {
				i.fail("UNKNOWN_EXCEPTION", l.CollectionReference+" is not a collection")
				continue
			}
			k := i.loops[n.Name]
			if k >= items[j].Len() {
				delete(i.loops, n.Name)
				i.next = l.NoMoreValues
				continue
			}
			i.loops[n.Name] = k + 1
			if l.IterationOrder == "Desc" {
				k = items[j].Len() - 1 - k
			}
			v := items[j].Item(k)
			r.set(i, n.Name, v)
			if r.limited {
				return
			}
			if l.AssignNextValueToReference != "" {
				if r.g.Deferred[l.CollectionReference] {
					target := l.AssignNextValueToReference
					typ := value.FieldType(r.g.Fields[target])
					if res := r.g.Resources[target]; res != nil {
						typ = res.Type
					}
					if !typ.Accepts(v.Type()) {
						i.fail("UNKNOWN_EXCEPTION", "Incompatible loop item type for "+target)
						continue
					}
				}
				r.set(i, l.AssignNextValueToReference, v)
				if r.limited {
					return
				}
			}
			i.next = l.NextValue
		}
	case "customErrors":
		r.customErrors(n, m)
	}
}

var tokens = regexp.MustCompile(`[0-9]+|and|or|[()]`)

func matches(logic string, values []bool) bool {
	logic = strings.ToLower(strings.TrimSpace(logic))
	switch logic {
	case "", "and":
		return !slices.Contains(values, false)
	case "or":
		return slices.Contains(values, true)
	}
	// The compiler validates this grammar. AND binds more tightly than OR.
	words := tokens.FindAllString(logic, -1)
	pos := 0
	var expr func() bool
	atom := func() bool {
		word := words[pos]
		pos++
		if word == "(" {
			v := expr()
			pos++
			return v
		}
		n, _ := strconv.Atoi(word)
		return values[n-1]
	}
	term := func() bool {
		v := atom()
		for pos < len(words) && words[pos] == "and" {
			pos++
			rhs := atom()
			v = v && rhs
		}
		return v
	}
	expr = func() bool {
		v := term()
		for pos < len(words) && words[pos] == "or" {
			pos++
			rhs := term()
			v = v || rhs
		}
		return v
	}
	return expr()
}
