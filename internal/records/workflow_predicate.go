package records

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"salescompel/internal/assignment"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// ErrWorkflowDate identifies the date format rejected by Metadata API.
var ErrWorkflowDate = errors.New("Invalid date (Valid date format 12/18/2026)")

// workflowField resolves a field a rule or a field update names, bare or as
// Object.Field.
func workflowField(o Object, name string) (Field, bool) {
	name = strings.TrimSpace(name)
	if object, field, qualified := strings.Cut(name, "."); qualified && strings.EqualFold(object, o.Name) {
		name = field
	}
	return rollupDetailField(o, name)
}

func CheckWorkflowCriterion(o Object, c assignment.Criterion) error {
	f, ok := workflowField(o, c.Field)
	if !ok {
		return fmt.Errorf("unknown workflow criterion field %q", c.Field)
	}
	_, _, err := workflowPredicate("", o, "col", f, c, nil, time.Time{}, time.UTC)
	return err
}

func workflowPredicate(tenant string, o Object, col string, f Field, c assignment.Criterion, args []any, now time.Time, loc *time.Location) (string, []any, error) {
	k, op := f.Kind(), c.Operation
	// A view date belongs to the reading user; the record has no such value.
	if metadata.IsViewDateField(f.Name) || c.ValueField != "" || k == fieldtype.MultiselectPicklist || !rollupOperationAllowed(f, op) {
		return "", nil, fmt.Errorf("unsupported criterion on %s", f.Name)
	}
	if rollupCaseInsensitive(k) || k == fieldtype.Picklist {
		col = "nullif(" + col + ", '')"
	}
	if k == fieldtype.Checkbox {
		col = "coalesce(" + col + ", false)"
		c.Value = workflowCheckboxValue(c.Value)
	}
	if c.Value == "" {
		switch op {
		case "equals":
			return col + " IS NULL", args, nil
		case "notEqual":
			return col + " IS NOT NULL", args, nil
		}
		return "", nil, fmt.Errorf("empty value for %s", op)
	}
	if k == fieldtype.Picklist {
		col = "coalesce(" + col + ", '')"
	}
	blank := op == "notEqual" || op == "notContain" || op == "lessThan" || op == "lessOrEqual"
	// Workflow and approval criteria can mix record type IDs and names.
	if f.Name == "RecordTypeId" && (op == "equals" || op == "notEqual") {
		n := len(args)
		values := strings.Split(c.Value, ",")
		for i, value := range values {
			values[i] = strings.TrimSpace(value)
		}
		pred := fmt.Sprintf(`EXISTS (SELECT FROM sc_setup.record_types rt
 CROSS JOIN unnest($%d::text[]) AS criteria(value)
 WHERE rt.tenant_id=$%d AND rt.sobject_type=$%d AND rt.id=%s
 AND lower(criteria.value) IN (lower(rt.id), lower(left(rt.id,15)), lower(rt.developer_name), lower(rt.name)))`, n+3, n+1, n+2, col)
		if op == "notEqual" {
			pred = "NOT " + pred
		}
		return pred, append(args, tenant, o.Name, values), nil
	}
	var pred string
	var err error
	if k == fieldtype.Date || k == fieldtype.DateTime {
		pred, args, err = workflowDatePredicate(col, k, c, args, now, loc)
	} else {
		pred, args, err = rollupPredicate(o, f, col, metadata.SummaryFilter{Operation: op, Value: c.Value}, args)
	}
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("coalesce((%s), %t)", pred, blank), args, nil
}

// Normalize workflow checkbox aliases before using the shared filter builder.
func workflowCheckboxValue(value string) string {
	switch value {
	case "True", "1":
		return "true"
	case "False", "0":
		return "false"
	default:
		return value
	}
}

func workflowDatePredicate(col string, k fieldtype.Kind, c assignment.Criterion, args []any, now time.Time, loc *time.Location) (string, []any, error) {
	if loc == nil {
		loc = time.UTC
	}
	param := func(t time.Time) string {
		cast := "::timestamptz"
		var v any = t
		if k == fieldtype.Date {
			v = t.Format(time.DateOnly)
			cast = "::date"
		}
		args = append(args, v)
		return "$" + strconv.Itoa(len(args)) + cast
	}
	value := strings.TrimSpace(c.Value)
	layouts := []string{"1/2/2006"}
	if k == fieldtype.DateTime {
		layouts = append(layouts, "1/2/2006 3:04 PM", "1/2/2006, 3:04 PM")
	}
	for _, layout := range layouts {
		if t, e := time.ParseInLocation(layout, value, loc); e == nil {
			p := param(t)
			return col + " " + rollupCompare[c.Operation] + " " + p, args, nil
		}
	}
	words := strings.Fields(strings.ToUpper(value))
	name := strings.Join(words, "_")
	n := 0
	if len(words) >= 3 {
		if count, e := strconv.Atoi(words[1]); e == nil {
			name = words[0] + "_N_" + strings.Join(words[2:], "_")
			n = count
		} else if count, e := strconv.Atoi(words[0]); e == nil && words[len(words)-1] == "AGO" {
			name = "N_" + strings.Join(words[1:], "_")
			n = count
		}
	}
	if base, count, ok := strings.Cut(name, ":"); ok {
		if !strings.Contains(base, "_N_") && !strings.HasPrefix(base, "N_") {
			return "", nil, ErrWorkflowDate
		}
		name = base
		var e error
		n, e = strconv.Atoi(count)
		if e != nil {
			return "", nil, ErrWorkflowDate
		}
	}
	start, end, e := soql.DateLiteralRange(soql.Literal{Kind: soql.LitDateLiteral, Text: name, N: n}, now, loc)
	if e != nil {
		return "", nil, ErrWorkflowDate
	}
	var pred string
	switch c.Operation {
	case "lessThan":
		pred = col + " < " + param(start)
	case "lessOrEqual":
		pred = col + " < " + param(end)
	case "greaterThan":
		pred = col + " >= " + param(end)
	case "greaterOrEqual":
		pred = col + " >= " + param(start)
	default:
		pred = "(" + col + " >= " + param(start) + " AND " + col + " < " + param(end) + ")"
		if c.Operation == "notEqual" {
			pred = "NOT " + pred
		}
	}
	return pred, args, nil
}
