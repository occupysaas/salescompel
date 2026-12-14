package bulk

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// msgInactiveCreator fails a job whose creating user was deactivated. Salesforce's
// text was not observed (G32: inactive creator); this one is SalesCompel's.
const msgInactiveCreator = "InvalidJob : The user who created this job is not active"

type colRole int

const (
	colData colRole = iota // a field value
	colID                  // the target Id of an update or delete
	colKey                 // the upsert key
	colRel                 // a relationship column (Account.ExternalKey)
)

type column struct {
	name   string
	field  metadata.Field
	role   colRole
	relErr *RowError // the fault a non-empty relationship cell raises
}

// plan is an upload's header resolved against the object as the creator
// sees it.
type plan struct {
	op, object, keyField string
	cols                 []column
	idCol, keyCol        int
	dups                 *keySet // canonical upsert keys seen more than once
}

// planHeader checks the header as Salesforce does before any row runs
// (D32-14). A fault comes back as the job's errorMessage; err is a storage
// failure.
func (s *Service) planHeader(ctx context.Context, j *Job, p policy.Principal, header []string) (*plan, string, error) {
	o, e := s.Records.Describe(ctx, p, j.Object)
	switch {
	case errors.Is(e, ErrInactiveCreator):
		return nil, msgInactiveCreator, nil
	case errors.Is(e, ErrUnknownObject):
		return nil, "InvalidJob : Unable to find object: " + j.Object, nil
	case e != nil:
		return nil, "", e
	}
	pl := &plan{op: j.Operation, object: o.Name, keyField: j.ExternalIDField, idCol: -1, keyCol: -1}
	deleting := j.Operation == "delete" || j.Operation == "hardDelete"
	if deleting {
		for _, h := range header {
			if !strings.EqualFold(h, "Id") {
				return nil, "InvalidBatch : The '" + j.Operation + "' batch must contain only ids", nil
			}
		}
	}
	seen := map[string]bool{}
	for i, h := range header {
		if seen[strings.ToLower(h)] {
			return nil, fmt.Sprintf("InvalidBatch : Duplicate field '%s' found at col: %d", h, i), nil
		}
		seen[strings.ToLower(h)] = true
		c := column{name: h}
		if rel, target, ok := strings.Cut(h, "."); ok {
			lookup, found := relationship(o, rel)
			if !found {
				return nil, "InvalidBatch : Field name not found : " + h, nil
			}
			c.role, c.field = colRel, lookup
			if c.relErr, e = s.relationshipFault(ctx, p, lookup, target, h); e != nil {
				return nil, "", e
			}
		} else {
			if blob, ok := metadata.BlobField(o.Name); ok && strings.EqualFold(blob.Name, h) {
				return nil, "InvalidBatch : Blob field " + blob.Name + " is not supported in Bulk API 2.0", nil
			}
			f, found := field(o, h)
			if !found {
				return nil, "InvalidBatch : Field name not found : " + h, nil
			}
			if f.Type == "base64" {
				return nil, "InvalidBatch : Blob field " + f.Name + " is not supported in Bulk API 2.0", nil
			}
			c.field = f
			switch {
			case strings.EqualFold(f.Name, "Id") && (j.Operation == "update" || deleting):
				c.role, pl.idCol = colID, i
			case j.Operation == "upsert" && strings.EqualFold(f.Name, j.ExternalIDField):
				c.role, pl.keyCol = colKey, i
			}
		}
		pl.cols = append(pl.cols, c)
	}
	return pl, "", nil
}

func relationship(o metadata.Object, name string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if f.RelationshipName != nil && strings.EqualFold(*f.RelationshipName, name) && len(f.ReferenceTo) > 0 {
			return f, true
		}
	}
	return metadata.Field{}, false
}

// relationshipFault is the row fault of a relationship column. A target
// field that is not a key fails as observed. SalesCompel does not resolve
// relationship columns by external ID yet (REST has no such lookup either),
// so a key target fails too, with SalesCompel's text (gap).
func (s *Service) relationshipFault(ctx context.Context, p policy.Principal, lookup metadata.Field, target, column string) (*RowError, error) {
	notKey := &RowError{Code: "INVALID_FIELD", Message: "Field name provided, " + target + " is not an External ID or indexed field for " + lookup.ReferenceTo[0]}
	o, e := s.Records.Describe(ctx, p, lookup.ReferenceTo[0])
	if errors.Is(e, ErrUnknownObject) {
		return notKey, nil
	} else if e != nil {
		return nil, e
	}
	if !records.IsExternalKey(o, target) {
		return notKey, nil
	}
	return &RowError{Code: "INVALID_FIELD", Message: "Relationship columns by external ID are not supported: " + column}, nil
}

// rowWork is one data row made ready for the record service.
type rowWork struct {
	data   map[string]any
	target string   // the Id (update, delete) or key value (upsert)
	echo   []string // the cells the success file echoes (D32-12)
}

// build converts one row. Empty cells are left out on every operation: on
// update and upsert that keeps the field, and on insert the field stays empty
// (or takes its default). #N/A sets null (D32-12).
func (pl *plan) build(cells []string) (rowWork, *RowError) {
	w := rowWork{data: map[string]any{}, echo: make([]string, len(cells))}
	for i, c := range pl.cols {
		cell := cells[i]
		switch c.role {
		case colID, colKey:
			w.echo[i] = cell
			if cell != nullMarker {
				w.target = strings.TrimSpace(cell)
			}
		case colRel:
			switch cell {
			case "":
			case nullMarker:
				w.data[c.field.Name] = nil
			default:
				return w, c.relErr
			}
		default:
			if cell == "" {
				continue
			}
			v, set, fault := CellToValue(c.field, cell, pl.op)
			if fault != nil {
				f := *fault
				f.Message = strings.Replace(f.Message, "Failed to deserialize field.", fmt.Sprintf("Failed to deserialize field at col %d.", i+1), 1)
				return w, &f
			}
			if set {
				w.data[c.field.Name] = v
				w.echo[i] = ValueToCell(c.field, v)
			}
		}
	}
	switch {
	case pl.op == "update" && w.target == "":
		return w, &RowError{Code: "MISSING_ARGUMENT", Message: "Id not specified in an update call"}
	case (pl.op == "delete" || pl.op == "hardDelete") && w.target == "":
		return w, &RowError{Code: "MISSING_ARGUMENT", Message: "Id not specified in a delete call"}
	case pl.op == "upsert" && pl.keyCol < 0:
		return w, &RowError{Code: "MISSING_ARGUMENT", Message: pl.keyField + " not specified"}
	case pl.op == "upsert" && pl.dups.repeated(dupKey(cells[pl.keyCol], pl.keyField)):
		return w, &RowError{Code: "DUPLICATE_VALUE", Message: "Duplicate external id specified: " + cells[pl.keyCol], Fields: []string{pl.keyField}}
	}
	return w, nil
}

// dupKey is the key a duplicate check compares: Ids exactly, other keys
// folded as upsert matches them. A blank key is never a duplicate (a blank
// Id creates, D32-22).
func dupKey(cell, keyField string) string {
	v := strings.TrimSpace(cell)
	if v == "" || v == nullMarker {
		return ""
	}
	if strings.EqualFold(keyField, "Id") {
		return v
	}
	c, e := records.CanonicalExternalID(v)
	if e != nil {
		return ""
	}
	return c
}

// apply runs one row through the record service.
func (pl *plan) apply(ctx context.Context, ops RecordOps, w rowWork) (string, bool, error) {
	switch pl.op {
	case "insert":
		id, e := ops.Create(ctx, pl.object, w.data)
		return id, true, e
	case "update":
		return w.target, false, ops.Update(ctx, pl.object, w.target, w.data)
	case "delete":
		return w.target, false, ops.Delete(ctx, pl.object, w.target)
	case "hardDelete":
		return w.target, false, ops.HardDelete(ctx, pl.object, w.target)
	case "upsert":
		return ops.UpsertBy(ctx, pl.object, pl.keyField, w.target, w.data)
	}
	return "", false, fmt.Errorf("bulk: unknown operation %q", pl.op)
}
