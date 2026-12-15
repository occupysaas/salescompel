package soql

import (
	"strings"

	"salescompel/internal/metadata"
)

// requireFlowFilter refuses a FlowVersionView query that does not filter on
// DurableId or FlowDefinitionViewId (D4, observed O1 of
// docs/compat/plan-66-flow-storage-activation.md). The filter must be a
// top-level conjunct of the bound WHERE: the WHERE itself, or an operand of
// its top-level AND chain, never under OR or NOT. It is an equality with a
// value or an IN list of values on the plain field. queryObj runs this for
// every query level, so a semi-join's inner query needs its own filter, and
// COUNT() is no exception. Other objects need no filter.
func requireFlowFilter(obj metadata.Object, where BoundExpr) error {
	if !strings.EqualFold(obj.Name, metadata.FlowVersionViewObject) {
		return nil
	}
	if hasFlowFilter(where) {
		return nil
	}
	return malformed("a filter on a reified column is required")
}

// hasFlowFilter reports a top-level conjunct that filters on a reified column.
func hasFlowFilter(e BoundExpr) bool {
	switch t := e.(type) {
	case *BoundAnd:
		for _, item := range t.Items {
			if hasFlowFilter(item) {
				return true
			}
		}
	case *BoundCmp:
		return t.Op == "=" && t.Right.Value != nil && reifiedColumn(t.Left)
	case *BoundIn:
		return !t.Not && t.Semi == nil && hasValue(t.Values) && reifiedColumn(t.Left)
	}
	return false
}

// reifiedColumn is DurableId or FlowDefinitionViewId itself: no path, no
// function and no aggregate.
func reifiedColumn(v BoundValue) bool {
	if len(v.Path) != 0 || v.Agg != "" || v.Func != "" || v.Label {
		return false
	}
	return strings.EqualFold(v.Field.Name, "DurableId") || strings.EqualFold(v.Field.Name, "FlowDefinitionViewId")
}

// hasValue reports an IN list with at least one value that is not null, as
// = null is no filter either.
func hasValue(values []Param) bool {
	for _, v := range values {
		if v.Value != nil {
			return true
		}
	}
	return false
}
