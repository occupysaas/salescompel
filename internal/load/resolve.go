package load

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// Column is one input column the load writes.
type Column struct {
	Index int
	Field metadata.Field
}

// rowShape maps an object file's header to the fields a load-mode insert
// takes. Header names match fields ignoring case and surrounding spaces, in
// any order. Columns the object lacks, read-only system columns
// (SystemModstamp, IsDeleted, LastViewedDate …), formulas and roll-ups are
// left out (spec "Values and audit fields").
type rowShape struct {
	object     metadata.Object
	idCol      int // -1 without an Id column
	deletedCol int // -1 without IsDeleted
	cols       []Column
	deferred   map[string]bool
	ignored    []string // stored fields the insert can't take
	late       []Column // deferred fields the insert can't take; pass 2 sets them
	// priced: an OpportunityLineItem file with UnitPrice and TotalPrice
	// columns. Salesforce takes either, and an export carries both, so a
	// row with a UnitPrice drops its TotalPrice (computed from it).
	unitCol, totalCol int
}

// systemColumns are read-only columns every export carries; dropping them
// loses nothing a report needs to mention.
var systemColumns = map[string]bool{"SystemModstamp": true, "LastViewedDate": true, "LastReferencedDate": true, "LastActivityDate": true}

// silentlyDropped reports a column the load ignores without a warning:
// system columns, formulas and roll-ups (the dry run reports those),
// compound fields, and computed name fields (a contact's Name). Other
// stored fields a load-mode insert can't take (auto-numbers …) are listed
// as ignored.
func silentlyDropped(f metadata.Field) bool {
	if f.Name == "IsPersonAccount" || f.Name == "PersonContactId" {
		return true
	}
	return systemColumns[f.Name] || f.Calculated || f.Compound() || f.NameField && !f.AutoNumber && f.Kind() != fieldtype.AutoNumber
}

func newRowShape(o metadata.Object, header []string, deferred []string) *rowShape {
	s := &rowShape{object: o, deferred: make(map[string]bool, len(deferred)), unitCol: -1, totalCol: -1}
	for _, name := range deferred {
		s.deferred[name] = true
	}
	var cols []Column
	cols, s.idCol, s.deletedCol, s.ignored = WrittenColumns(o, header)
	for _, c := range cols {
		if records.LoadCreateable(o.Name, c.Field) && !c.Field.Compound() {
			s.cols = append(s.cols, c)
			if o.Name == "OpportunityLineItem" {
				switch c.Field.Name {
				case "UnitPrice":
					s.unitCol = c.Index
				case "TotalPrice":
					s.totalCol = c.Index
				}
			}
		} else if s.deferred[c.Field.Name] {
			s.late = append(s.late, c)
		} else if !silentlyDropped(c.Field) {
			// An update-only reference outside the plan is ignored in header order.
			// The conditional TotalPrice warning always follows the ordinary fields.
			pos := len(s.ignored)
			for i, name := range s.ignored {
				if (o.Name == "OpportunityLineItem" && name == "TotalPrice") || colIndex(header, name) > c.Index {
					pos = i
					break
				}
			}
			s.ignored = slices.Insert(s.ignored, pos, c.Field.Name)
		}
	}
	return s
}

// WrittenColumns returns writable columns in header order across both passes.
// When both price columns are present, TotalPrice is ignored on rows with UnitPrice.
func WrittenColumns(o metadata.Object, header []string) (cols []Column, idCol, deletedCol int, ignored []string) {
	idCol, deletedCol = -1, -1
	ignored = []string{}
	var unit, total bool
	seen := map[string]bool{}
	for i, h := range header {
		name := strings.ToLower(strings.TrimSpace(h))
		if seen[name] {
			continue
		}
		seen[name] = true
		switch name {
		case "id":
			idCol = i
			continue
		case "isdeleted":
			deletedCol = i
			continue
		}
		for _, f := range o.Fields {
			if strings.EqualFold(f.Name, name) {
				switch {
				case records.LoadCreateable(o.Name, f) && !f.Compound():
					cols = append(cols, Column{i, f})
					unit = unit || f.Name == "UnitPrice"
					total = total || f.Name == "TotalPrice"
				case len(f.ReferenceTo) > 0 && records.LoadUpdateable(o.Name, f):
					cols = append(cols, Column{i, f})
				case !silentlyDropped(f):
					ignored = append(ignored, f.Name)
				}
				break
			}
		}
	}
	if o.Name == "OpportunityLineItem" && unit && total {
		ignored = append(ignored, "TotalPrice")
	}
	return cols, idCol, deletedCol, ignored
}

func cell(cells []string, i int) string {
	if i < 0 || i >= len(cells) {
		return ""
	}
	return cells[i]
}

// ownerFields always name users; an unresolved one is left to the record
// service's default (the acting user) with a warning, never a failure.
var ownerFields = map[string]bool{"OwnerId": true, "CreatedById": true, "LastModifiedById": true}

// rowBuilder turns a row's cells into record data within one chunk.
type rowBuilder struct {
	tx       pgx.Tx
	ids      *IDMap
	shape    *rowShape
	canRead  map[string]bool // owner user ID -> can read the object
	actorID  string
	tenantID string
}

// build resolves and converts one row's cells (spec "Resolving a reference
// cell"). fault is the row's failure; warns are its warnings if it loads.
func (b *rowBuilder) build(ctx context.Context, cells []string) (data map[string]any, warns []warning, fault *bulk.RowError, err error) {
	return b.buildCells(ctx, cells, b.shape.cols, false)
}

func (b *rowBuilder) buildCells(ctx context.Context, cells []string, cols []Column, update bool) (data map[string]any, warns []warning, fault *bulk.RowError, err error) {
	data = map[string]any{}
	if !update {
		for _, c := range b.shape.late {
			if cell(cells, c.Index) != "" {
				warns = append(warns, warning{"deferred", c.Field.Name})
			}
		}
	}
	for _, c := range cols {
		if c.Index < 0 {
			continue
		}
		v := cell(cells, c.Index)
		if c.Index == b.shape.totalCol && cell(cells, b.shape.unitCol) != "" {
			continue // TotalPrice is Quantity x UnitPrice; the service computes it
		}
		f := c.Field
		if v == "" {
			if update && !b.shape.deferred[f.Name] {
				data[f.Name] = nil
				if f.Type == "boolean" || f.Kind().DescribeType() == "boolean" {
					// A checkbox has no null; false is what the store keeps,
					// so a repeat compares equal.
					data[f.Name] = false
				}
			}
			continue
		}
		if len(f.ReferenceTo) == 0 {
			value, set, fault := bulk.CellToValue(f, v, "insert")
			if fault != nil {
				return nil, nil, fault, nil
			}
			if set {
				data[f.Name] = value
			}
			continue
		}
		if b.shape.deferred[f.Name] {
			// Left null in pass 1; the references phase sets it.
			warns = append(warns, warning{"deferred", f.Name})
			continue
		}
		target, ok, err := b.resolve(ctx, f, v)
		if err != nil {
			return nil, nil, nil, err
		}
		switch {
		case ok:
			data[f.Name] = target
			if f.Name == "OwnerId" {
				read, err := b.ownerCanRead(ctx, target)
				if err != nil {
					return nil, nil, nil, err
				}
				if !read {
					warns = append(warns, warning{codeOwnerNoRead, ""})
				}
			}
		case f.Nillable || ownerFields[f.Name]:
			warns = append(warns, warning{codeUnresolved, f.Name})
			if update {
				if ownerFields[f.Name] {
					data[f.Name] = b.actorID
				} else {
					data[f.Name] = nil
				}
			}
		default:
			return nil, nil, &bulk.RowError{Code: "INVALID_CROSS_REFERENCE_KEY", Message: "invalid cross reference id", Fields: []string{f.Name}}, nil
		}
	}
	return data, warns, nil, nil
}

// resolve looks a reference cell up in the ID map. The target object must
// be one the field allows.
func (b *rowBuilder) resolve(ctx context.Context, f metadata.Field, v string) (string, bool, error) {
	key, ok := mapKey(v)
	if !ok {
		return "", false, nil
	}
	target, object, found, err := b.ids.Lookup(ctx, b.tx, key)
	if err != nil || !found {
		return "", false, err
	}
	return target, allows(f, object), nil
}

// ownerCanRead reports whether a user owner can read the object. Load mode
// accepts an owner who can't, and the load reports it as a warning.
func (b *rowBuilder) ownerCanRead(ctx context.Context, owner string) (bool, error) {
	if owner == b.actorID || !strings.HasPrefix(owner, "005") {
		return true, nil
	}
	if read, ok := b.canRead[owner]; ok {
		return read, nil
	}
	perms, _, err := policy.LoadPermissions(ctx, b.tx, b.tenantID, owner)
	if err != nil {
		return false, err
	}
	read := perms.Object(b.shape.object.Name).Read
	b.canRead[owner] = read
	return read, nil
}
