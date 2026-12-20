package flow

import (
	"strconv"
	"strings"
	"unicode"

	"salescompel/internal/flow/value"
)

const assignOperators = "Assign Add Subtract AddItem AddAtStart RemoveFirst RemoveAll RemoveAfterFirst RemoveBeforeFirst RemovePosition RemoveUncommon AssignCount"
const compareOperators = "EqualTo NotEqualTo GreaterThan LessThan GreaterThanOrEqualTo LessThanOrEqualTo StartsWith EndsWith Contains IsNull In NotIn IsBlank IsEmpty"

func (c *compiler) logic(e *xmlOption, n *Node) {
	switch n.Kind {
	case "assignments":
		n.Next = c.connector(e, "connector")
		for _, ch := range e.Children {
			if ch.XMLName.Local == "assignmentItems" {
				item := c.assignment(ch, "assignToReference", ch.field("assignToReference"), ch.field("operator"))
				n.Assign = append(n.Assign, item)
			}
		}
	case "decisions":
		n.DefaultNext = c.connector(e, "defaultConnector")
		for _, ch := range e.Children {
			if ch.XMLName.Local == "rules" {
				n.Rules = append(n.Rules, c.rule(ch))
			}
		}
	case "loops":
		l := &Loop{CollectionReference: e.field("collectionReference"), IterationOrder: e.field("iterationOrder"), AssignNextValueToReference: e.field("assignNextValueToReference"), NextValue: c.connector(e, "nextValueConnector"), NoMoreValues: c.connector(e, "noMoreValuesConnector")}
		src := c.reference(e.at("collectionReference"), l.CollectionReference, false)
		if src != nil && !src.Collection {
			c.unsupported(e.at("collectionReference"), "loop over a scalar")
		}
		if l.AssignNextValueToReference != "" {
			dst := c.reference(e.at("assignNextValueToReference"), l.AssignNextValueToReference, true)
			if src != nil && dst != nil {
				item := *src
				item.Collection = false
				if !dst.Accepts(item) {
					c.unsupported(e.at("assignNextValueToReference"), "loop item type")
				}
			}
		}
		if l.IterationOrder == "" {
			l.IterationOrder = "Asc"
		}
		if !listed("Asc Desc", l.IterationOrder) {
			c.unsupported(e.at("iterationOrder"), l.IterationOrder)
		}
		n.Loop = l
	}
}
func (c *compiler) assignment(e *xmlOption, field, target, operator string) AssignItem {
	left := c.reference(e.at(field), target, true)
	if c.g.IsProcess() && operator != "Assign" && operator != "AssignCount" {
		base, _, _ := strings.Cut(target, ".")
		owner := c.element.field("name")
		c.resourceRefs[owner] = append(c.resourceRefs[owner], base)
	}
	v, right := c.requiredOperand(e, "value")
	if !listed(assignOperators, operator) || left != nil && right != nil && !left.CanAssign(operator, *right) {
		c.unsupported(e.at("operator"), operator)
	}
	return AssignItem{Target: target, Operator: operator, Value: v}
}

func (c *compiler) requiredOperand(e *xmlOption, k string) (Operand, *value.Type) {
	ch := e.child(k)
	if ch == nil {
		c.unsupported(e, "missing "+k)
		return Operand{}, nil
	}
	return c.operand(ch)
}

// Process Builder omits the value element to encode its null choice (N1).
func (c *compiler) processOperand(e *xmlOption, key string, left *value.Type, allowNull bool) (Operand, *value.Type) {
	if allowNull && c.g.IsProcess() && e.child(key) == nil {
		var null value.Value
		if left != nil {
			null = value.Null(*left)
		}
		return Operand{Literal: &null}, left
	}
	return c.requiredOperand(e, key)
}

func (c *compiler) rule(e *xmlOption) Rule {
	r := Rule{Name: e.field("name"), ConditionLogic: e.field("conditionLogic"), Next: c.connector(e, "connector")}
	for _, ch := range e.Children {
		if ch.XMLName.Local != "conditions" {
			continue
		}
		cond := Condition{Left: ch.field("leftValueReference"), Operator: ch.field("operator")}

		if c.g.ProcessType == "Flow" && listed("WasVisited WasSelected WasSet", cond.Operator) {
			operand, right := c.requiredOperand(ch, "rightValue")
			cond.Right = operand
			n := c.g.Nodes[cond.Left]
			valid := cond.Operator == "WasVisited" && n != nil && n.Kind == "screens" || cond.Operator == "WasSelected" && c.g.Choices[cond.Left] != nil
			if !valid || right != nil && (right.Kind != value.KBoolean || right.Collection) {
				c.unsupported(ch.at("operator"), cond.Operator)
			}
			r.Conditions = append(r.Conditions, cond)
			continue
		}
		left := c.reference(ch.at("leftValueReference"), cond.Left, false)
		operand, right := c.processOperand(ch, "rightValue", left, listed("EqualTo NotEqualTo", cond.Operator))
		cond.Right = operand
		if cond.Operator == "IsChanged" && c.g.Trigger != nil {
			if !strings.HasPrefix(cond.Left, "$Record.") || strings.Count(cond.Left, ".") > 1 || right == nil || right.Kind != value.KBoolean || right.Collection {
				c.unsupported(ch.at("operator"), cond.Operator)
			} else if left != nil || c.snap == nil {
				c.reference(ch, "$Record__Prior."+strings.TrimPrefix(cond.Left, "$Record."), false)
			}
		} else if !listed(compareOperators, cond.Operator) || left != nil && right != nil && !left.CanCompare(cond.Operator, *right) {
			c.unsupported(ch.at("operator"), cond.Operator)
		}
		r.Conditions = append(r.Conditions, cond)
	}
	if r.ConditionLogic == "" {
		r.ConditionLogic = "and"
	}
	if !validConditionLogic(r.ConditionLogic, len(r.Conditions)) {
		c.unsupported(e.at("conditionLogic"), r.ConditionLogic)
	}
	return r
}

// A custom expression alternates numbered conditions and binary operators.
// Parentheses may group any complete subexpression.
func validConditionLogic(s string, count int) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "and" || s == "or" {
		return true
	}
	depth := 0
	needTerm := true
	for len(s) > 0 {
		switch {
		case s[0] == '(' && needTerm:
			depth++
			s = s[1:]
		case s[0] == ')' && !needTerm && depth > 0:
			depth--
			s = s[1:]
		case needTerm:
			i := 0
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
			n, err := strconv.Atoi(s[:i])
			if err != nil || n < 1 || n > count {
				return false
			}
			s = s[i:]
			needTerm = false
		case strings.HasPrefix(s, "and"):
			s = s[3:]
			needTerm = true
		case strings.HasPrefix(s, "or"):
			s = s[2:]
			needTerm = true
		default:
			return false
		}
		s = strings.TrimLeftFunc(s, unicode.IsSpace)
	}
	return depth == 0 && !needTerm
}

func (c *compiler) declareProcessOutcomes(doc *xmlOption) {
	if !c.g.IsProcess() {
		return
	}
	for _, e := range doc.Children {
		if e.XMLName.Local != "decisions" {
			continue
		}
		c.element = e
		for _, rule := range e.Children {
			name := rule.field("name")
			if rule.XMLName.Local != "rules" || name == "" {
				continue
			}
			if c.names[name] != "" {
				c.invalid(rule, name)
				continue
			}
			c.names[name] = "decisions"
			c.g.Resources[name] = &Resource{Name: name, Kind: Outcome, Decision: e.field("name"), Type: value.Type{Kind: value.KBoolean}}
		}
	}
}
