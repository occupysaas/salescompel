package bulk

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

const nullMarker = "#N/A"

// CellToValue converts one uploaded cell to the value the record layer takes
// (nil, bool, json.Number or string). An empty cell is empty on insert and not
// set on update and upsert; "#N/A" is null on every operation (D32-12). The
// conversion checks only syntax and range; the record layer owns the rest.
func CellToValue(f metadata.Field, cell string, op string) (any, bool, *RowError) {
	if cell == "" {
		return nil, op != "update" && op != "upsert", nil
	}
	if cell == nullMarker {
		return nil, true, nil
	}
	k := f.Kind()
	switch {
	case k == fieldtype.Checkbox:
		switch strings.ToLower(cell) {
		case "true", "1":
			return true, true, nil
		case "false", "0":
			return false, true, nil
		}
		return nil, false, cellFault(f, "'"+cell+"' is not valid for type xsd:boolean, should be '0', '1', 'true' or 'false'")
	case k.Numeric():
		p, s := f.NumericBounds()
		if p < 1 {
			p, s = 18, 0
		}
		d, err := fieldtype.Decimal(json.Number(cell), p, s)
		if errors.Is(err, fieldtype.ErrRange) {
			return nil, false, &RowError{Code: "NUMBER_OUTSIDE_VALID_RANGE", Message: "Number is outside the field's valid range", Fields: []string{f.Name}}
		}
		if err != nil {
			return nil, false, cellFault(f, "'"+cell+"' is not a valid value for the type xsd:double")
		}
		return fieldtype.DecimalJSON(d), true, nil
	case k == fieldtype.Date:
		d, err := fieldtype.ParseDate(cell)
		if err != nil {
			return nil, false, cellFault(f, "'"+cell+"' is not a valid value for the type xsd:date")
		}
		return d, true, nil
	case k == fieldtype.DateTime:
		t, err := fieldtype.ParseDateTime(cell)
		if err != nil {
			return nil, false, cellFault(f, "'"+cell+"' is not a valid value for the type xsd:dateTime")
		}
		return t.Format(dateTimeCell), true, nil
	}
	return cell, true, nil
}

func cellFault(f metadata.Field, why string) *RowError {
	return &RowError{Code: "INVALID_FIELD", Message: "Failed to deserialize field. Due to, " + why, Fields: []string{f.Name}}
}

const dateTimeCell = "2006-01-02T15:04:05.000Z"

// ValueToCell renders a stored value in the query export and success-file
// formats (D32-26): null empty, doubles with a fractional digit, date-times
// with milliseconds and Z.
func ValueToCell(f metadata.Field, v any) string {
	if v == nil {
		return ""
	}
	switch f.Kind() {
	case fieldtype.Checkbox:
		if b, ok := v.(bool); ok {
			return strconv.FormatBool(b)
		}
	case fieldtype.Number, fieldtype.Currency, fieldtype.Percent:
		return numberCell(f, v)
	case fieldtype.Date:
		if t, ok := v.(time.Time); ok {
			return t.Format("2006-01-02")
		}
		if s, ok := v.(string); ok && len(s) >= 10 {
			return s[:10]
		}
	case fieldtype.DateTime:
		if t, ok := v.(time.Time); ok {
			return t.UTC().Format(dateTimeCell)
		}
		if t, err := fieldtype.ParseDateTime(v); err == nil {
			return t.Format(dateTimeCell)
		}
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func numberCell(f metadata.Field, v any) string {
	var s string
	switch t := v.(type) {
	case string:
		s = t
	case json.Number:
		s = string(t)
	case float64:
		s = strconv.FormatFloat(t, 'f', -1, 64)
	default:
		s = fmt.Sprint(v)
	}
	whole, frac, _ := strings.Cut(s, ".")
	frac = strings.TrimRight(frac, "0")
	if f.Type == "int" {
		frac = ""
	} else if frac == "" {
		frac = "0"
	}
	if whole == "" || whole == "-" {
		whole += "0"
	}
	if whole == "-0" && (frac == "" || frac == "0") {
		whole = "0"
	}
	if frac == "" {
		return whole
	}
	return whole + "." + frac
}
