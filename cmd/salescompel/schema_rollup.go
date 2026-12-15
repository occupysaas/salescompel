package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/rollup"
)

// summaryFilterItem is one entry of summaryFilterItems in a --definition
// file. Its field is bare or qualified with the detail object.
type summaryFilterItem struct {
	Field      string `json:"field"`
	Operation  string `json:"operation"`
	Value      string `json:"value"`
	ValueField string `json:"valueField"`
}

// summaryMembers are the top-level definition members that describe a
// roll-up summary.
var summaryMembers = []string{"summaryForeignKey", "summarizedField", "summaryOperation", "summaryFilterItems"}

// hasSummaryMembers reports whether the JSON object raw names at least one
// summary member at its top level. Names match in any case, as the strict
// decoder matches them.
func hasSummaryMembers(raw []byte) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return false
	}
	for key := range top {
		for _, member := range summaryMembers {
			if strings.EqualFold(key, member) {
				return true
			}
		}
	}
	return false
}

// summaryFrom builds the roll-up definition of a decoded definition file.
// The foreign key must be qualified with the detail object; the summarized
// field and each filter field may be bare or qualified with that same
// object. Every reference comes out bare. The operation is kept as written.
func summaryFrom(d definitionFile) (*metadata.Summary, error) {
	detail, fk, ok := splitPair(d.SummaryForeignKey)
	if !ok {
		return nil, errors.New("summaryForeignKey must name the detail object and its master-detail field, as Detail__c.Master__c")
	}
	s := &metadata.Summary{Detail: detail, ForeignKey: fk, Operation: d.SummaryOperation}
	var err error
	if s.Field, err = rollup.FieldRef(detail, d.SummarizedField); err != nil {
		return nil, err
	}
	for _, item := range d.SummaryFilterItems {
		name, err := rollup.FieldRef(detail, item.Field)
		if err != nil {
			return nil, err
		}
		s.Filters = append(s.Filters, metadata.SummaryFilter{Field: name, Operation: item.Operation, Value: item.Value, ValueField: item.ValueField})
	}
	return s, nil
}

// missingStandardDetail reports whether detail names a standard object the
// catalog does not have, the rule metadeploy's missingStandard applies.
func missingStandardDetail(s metadata.Snapshot, detail string) bool {
	_, err := s.Object(detail)
	return detail != "" && err != nil && !strings.HasSuffix(detail, "__c")
}

// splitPair splits "Object.Field" into its two parts. ok is false unless
// there are exactly two non-empty parts.
func splitPair(s string) (object, field string, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// createRollupField classifies a roll-up summary definition and stores it in
// one owner transaction. A supported definition becomes a live field whose
// calculation job runs to the end before the command returns; an
// unsupported one is kept as a stored artifact with its reason; an invalid
// one is refused and nothing is stored.
func createRollupField(ctx context.Context, pool *pgxpool.Pool, req schemaRequest, out io.Writer) error {
	var (
		verdict rollup.Verdict
		reason  string
		field   metadata.Field
		stored  metadata.StoredField
	)
	err := metadata.OwnerTx(ctx, pool, req.Tenant, func(tx pgx.Tx) error {
		snapshot, err := metadata.Load(ctx, tx, req.Tenant)
		if err != nil {
			return err
		}
		verdict, reason, err = rollup.Classify(snapshot, nil, req.Field)
		if d := req.Field.Summary; d != nil && missingStandardDetail(snapshot, d.Detail) {
			// As a deploy does: Classify checks only details the catalog
			// has, and a standard object SalesCompel lacks is kept as text.
			verdict, reason, err = rollup.Unsupported, "the detail object is a standard object", nil
		}
		switch {
		case verdict == rollup.Invalid || err != nil:
			if err == nil {
				err = errors.New("the roll-up summary definition is not valid")
			}
			return err
		case verdict == rollup.Unsupported:
			if req.Stored == nil {
				return errors.New("the roll-up summary definition has no source to keep")
			}
			if stored, err = metadata.CreateStoredFieldTx(ctx, tx, req.Tenant, req.Field.Object, req.Stored); err != nil {
				return err
			}
		default:
			if field, err = metadata.CreateFieldTx(ctx, tx, req.Tenant, req.Field); err != nil {
				return err
			}
		}
		return metadata.BumpRevisionTx(ctx, tx, req.Tenant)
	})
	if err != nil {
		return err
	}
	if verdict == rollup.Unsupported {
		return json.NewEncoder(out).Encode(map[string]string{"name": stored.Name, "label": stored.Label, "type": "RollupSummary",
			"status": "stored-not-enforced", "reason": reason})
	}
	if err = rollup.RunToEnd(ctx, pool, req.Tenant, field.ID); err != nil {
		return fmt.Errorf("roll-up field %s.%s was created, but its values are not all calculated yet; the metadata worker continues the calculation: %w",
			req.Field.Object, field.Name, err)
	}
	return json.NewEncoder(out).Encode(field)
}

// recalculateRollup queues a fresh calculation of the roll-up field named
// by req.Target and runs it to the end.
func recalculateRollup(ctx context.Context, pool *pgxpool.Pool, req schemaRequest) (map[string]string, error) {
	object, field, ok := splitPair(req.Target)
	if !ok {
		return nil, errors.New("--field must name the object and the roll-up field, as Object__c.Field__c")
	}
	if err := rollup.Recalculate(ctx, pool, req.Tenant, object, field); err != nil {
		return nil, err
	}
	return map[string]string{"tenant": req.Tenant, "object": object, "field": field, "status": "done"}, nil
}

// inspectRollups adds the definition ("summary") and the calculation state
// ("rollupStatus": ready, calculating or failed) to every roll-up summary
// field in v, the output of metadata.Inspect(s). tx is scoped to s's tenant.
func inspectRollups(ctx context.Context, tx pgx.Tx, s metadata.Snapshot, v map[string]any) error {
	status, err := rollup.Status(ctx, tx, s.Tenant)
	if err != nil {
		return err
	}
	objects, _ := v["Objects"].([]map[string]any)
	for _, o := range s.Objects {
		for _, f := range metadata.RollupsOn(o) {
			m := inspectedField(objects, o.Name, f.Name)
			if m == nil {
				continue
			}
			state := status[f.ID]
			if state == "" {
				state = "ready"
			}
			m["summary"], m["rollupStatus"] = f.Options.Summary, state
		}
	}
	return nil
}

// inspectedField finds the map of object.field in Inspect's object list,
// or nil.
func inspectedField(objects []map[string]any, object, field string) map[string]any {
	for _, o := range objects {
		if o["name"] != object {
			continue
		}
		fields, _ := o["fields"].([]map[string]any)
		for _, m := range fields {
			if m["name"] == field {
				return m
			}
		}
	}
	return nil
}
