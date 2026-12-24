package reconcile

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

type inputRow struct {
	n        int64
	cells    []string
	expected Expected
}

type objectCheck struct {
	*comparison
	*objectPart
	obj     metadata.Object
	byValue bool
}

func fieldCell(header, cells []string, field string) string {
	return strings.TrimSpace(rowCell(cells, slices.IndexFunc(header, func(h string) bool { return strings.EqualFold(h, field) })))
}

func truth(v string) bool { return strings.EqualFold(v, "true") || v == "1" }
func sourceKey(v string) string {
	if len(v) == 18 {
		v = v[:15]
	}
	id, _ := recordid.Normalize("", v)
	return id
}

func (s *comparison) object(ctx context.Context, name string, parts []*objectPart) error {
	o, err := s.cat.Object(name)
	if err != nil {
		o = metadata.Object{Name: name}
	}
	if err = s.in.prepare(ctx, parts); err != nil {
		return err
	}
	c := objectCheck{comparison: s, obj: o, byValue: s.run == nil || (!mappingOnly(o.Name) && !load.MovesAsMetadata(o.Name) && o.Name != "Pricebook2")}
	if _, err = s.temp.Exec(ctx, "TRUNCATE reconcile_seen,reconcile_hashes"); err != nil {
		return err
	}
	result := s.report.result(o.Name)
	for _, part := range parts {
		if s.run != nil && (c.objectPart == nil || c.source != part.source) {
			if _, err = s.temp.Exec(ctx, "TRUNCATE reconcile_outcomes"); err != nil {
				return err
			}
			if err = c.collectOutcomes(ctx, part.source); err != nil {
				return err
			}
		}
		c.objectPart = part
		if err = c.scan(ctx); err != nil {
			return err
		}
	}
	if c.byValue && o.Queryable && (!s.in.delta() || s.in.merged()) {
		if err = c.reverse(ctx); err != nil {
			return err
		}
	}
	hashes, err := s.temp.Query(ctx, "SELECT hash FROM reconcile_hashes ORDER BY hash COLLATE \"C\"")
	if err != nil {
		return err
	}
	defer hashes.Close()
	result.Digest = digestSorted(func(yield func(string) bool) {
		for hashes.Next() {
			var hash string
			if err = hashes.Scan(&hash); err != nil || !yield(hash) {
				return
			}
		}
	})
	if err != nil {
		return err
	}
	if err = hashes.Err(); err != nil {
		return err
	}
	if s.o.Progress != nil {
		_, err = fmt.Fprintf(s.o.Progress, "reconcile %s: %d rows compared\n", o.Name, result.InputRows)
	}
	return err
}

func (c *objectCheck) scan(ctx context.Context) error {
	rows := make([]inputRow, 0, c.o.Chunk)
	flush := func() error {
		if len(rows) == 0 {
			return nil
		}
		err := c.rb.Within(ctx, c.actor, func(tx pgx.Tx, ops *records.Tx) error {
			if c.deleted {
				return c.deletions(ctx, tx, ops, rows)
			}
			return c.chunk(ctx, tx, ops, rows)
		})
		rows = rows[:0]
		return err
	}
	problems, err := c.Rows(func(n int, cells []string) error {
		rows = append(rows, inputRow{n: int64(n), cells: slices.Clone(cells)})
		if len(rows) == cap(rows) {
			return flush()
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", errInvalid, problems[0].Code)
	}
	return flush()
}

func (c *objectCheck) chunk(ctx context.Context, tx pgx.Tx, ops *records.Tx, rows []inputRow) error {
	var m Mapper = IdentityMapper(c.cat)
	if c.run != nil {
		m = LoadMapper(c.run)
	}
	e := NewExpecter(c.cat, c.obj, c.header, m, c.actor.User, c.report.Mode)
	o := c.report.result(c.obj.Name)
	if !c.in.merged() {
		o.Ignored = e.Ignored()
	} else {
		for _, name := range e.Ignored() {
			if !slices.Contains(o.Ignored, name) {
				o.Ignored = append(o.Ignored, name)
			}
		}
	}
	fields := map[string]bool{}
	var ids, seen []string
	for i := range rows {
		r := &rows[i]
		var err error
		r.expected, err = e.Expect(ctx, tx, r.cells)
		if err != nil {
			return err
		}
		source := fieldCell(c.header, r.cells, "Id")
		if c.in.merged() {
			seen = append(seen, r.expected.TargetID)
		} else if !c.in.delta() {
			seen = append(seen, sourceKey(source))
		}
		if c.run != nil {
			if err = c.users(ctx, tx, m, *r); err != nil {
				return err
			}
		}
		if c.onlyMapping(*r) {
			if c.obj.Name == "Group" && fieldCell(c.header, r.cells, "Type") == "Queue" && r.expected.TargetID == "" {
				target, obj, _, ok, err := m.Map(ctx, tx, source)
				if err != nil {
					return err
				}
				if ok && obj == "User" {
					r.expected.TargetID = target
				}
			}
			continue
		}
		c.byValue = true
		if r.expected.TargetID != "" {
			ids = append(ids, r.expected.TargetID)
		}
		for k := range r.expected.Values {
			fields[k] = true
		}
	}
	if err := c.markSeen(ctx, seen); err != nil {
		return err
	}
	live, err := c.lookup(ctx, ops, ids, fields)
	if err != nil {
		return err
	}
	for _, r := range rows {
		o.InputRows++
		if c.onlyMapping(r) {
			o.NotCompared++
			if r.expected.TargetID == "" && c.obj.Name != "User" && !load.MovesAsMetadata(c.obj.Name) && !(c.obj.Name == "Organization" && sourceKey(fieldCell(c.header, r.cells, "Id")) == c.run.SourceOrg) {
				d := Difference{Row: r.n, SourceID: sourceKey(fieldCell(c.header, r.cells, "Id")), Code: CodeRecordMissing}
				left := load.LeftOutAccess(c.obj.Name, func(column string) string { return fieldCell(c.header, r.cells, column) })
				if left != "" {
					d.Code = left
				}
				if err = c.add(ctx, c.obj.Name, d, left != ""); err != nil {
					return err
				}
			}
			continue
		}
		if err = c.row(ctx, tx, ops, r, live[r.expected.TargetID]); err != nil {
			return err
		}
	}
	return nil
}

func (c *objectCheck) onlyMapping(r inputRow) bool {
	return c.run != nil && (mappingOnly(c.obj.Name) || load.MovesAsMetadata(c.obj.Name) || c.obj.Name == "Pricebook2" && truth(fieldCell(c.header, r.cells, "IsStandard")))
}

func (c *objectCheck) lookup(ctx context.Context, ops *records.Tx, ids []string, fields map[string]bool) (map[string]map[string]any, error) {
	rows := map[string]map[string]any{}
	if len(ids) == 0 {
		return rows, nil
	}
	fields["Id"] = true
	for _, k := range []string{"SystemModstamp", "IsDeleted"} {
		if _, err := c.cat.Field(c.obj.Name, k); err == nil {
			fields[k] = true
		}
	}
	if c.obj.Name == "ContentVersion" {
		fields["Checksum"] = true
	}
	if c.obj.Name == "Pricebook2" {
		fields["IsStandard"] = true
	}
	// SOQL normalizes 15-character literals and limits WHERE to 4,000 characters.
	for i, id := range ids {
		if _, err := recordid.Normalize("", id); err != nil {
			return nil, err
		}
		ids[i] = id[:15]
	}
	q := "SELECT " + strings.Join(slices.Sorted(maps.Keys(fields)), ",") + " FROM " + c.obj.Name + " WHERE Id IN ('" + strings.Join(ids, "','") + "')"
	err := ops.QueryEach(ctx, q, true, c.o.Chunk, func(_ []soql.BoundColumn, b []map[string]any) error {
		for _, r := range b {
			id, _ := r["Id"].(string)
			rows[id] = r
		}
		return nil
	})
	return rows, err
}

func stamp(row map[string]any) time.Time {
	v, _ := row["SystemModstamp"].(string)
	s, _ := Canonical(metadata.Field{Type: "datetime"}, v)
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func (c *objectCheck) row(ctx context.Context, tx pgx.Tx, ops *records.Tx, r inputRow, live map[string]any) error {
	e := r.expected
	obj := c.obj.Name
	o := c.report.result(obj)
	d := Difference{Row: r.n, SourceID: sourceKey(fieldCell(c.header, r.cells, "Id")), TargetID: e.TargetID}
	if live == nil || live["IsDeleted"] == true {
		o.Absent++
		return c.absent(ctx, r, d, live != nil)
	}
	actual := map[string]string{}
	for field := range e.Values {
		f, err := c.cat.Field(obj, field)
		if err != nil {
			return err
		}
		actual[field], err = Canonical(f, live[field])
		if err != nil {
			return fmt.Errorf("cannot canonicalize %s.%s", obj, field)
		}
	}
	hash := RecordHash(actual)
	equal := hash == RecordHash(e.Values)
	for _, field := range slices.Sorted(maps.Keys(e.Rules)) {
		if equal || actual[field] == e.Values[field] {
			d.Code, d.Fields = e.Rules[field], []string{field}
			if err := c.add(ctx, obj, d, false); err != nil {
				return err
			}
		}
	}
	if !equal {
		kept, err := c.keptFields(ctx, r.n, d.SourceID)
		if err != nil {
			return err
		}
		var conflicts []string
		changed := stamp(live).After(c.report.ReferenceTime)
		if f, err := c.cat.Field(obj, "SystemModstamp"); err == nil && stamp(live).Unix() == c.report.ReferenceTime.Unix() {
			// The query wire format discards fractional seconds. Resolve ties
			// against the stored stamp only for the live row the actor read.
			err = tx.QueryRow(ctx, "SELECT "+pgx.Identifier{f.Column}.Sanitize()+">$3 FROM "+c.obj.TableSQL()+" WHERE tenant_id=$1 AND id=$2", c.o.Tenant, e.TargetID, c.report.ReferenceTime).Scan(&changed)
			if err != nil {
				return err
			}
		}
		for _, field := range slices.Sorted(maps.Keys(e.Values)) {
			if actual[field] == e.Values[field] {
				continue
			}
			if slices.Contains(kept, field) {
				conflicts = append(conflicts, field)
				continue
			}
			d.Code = CodeValueDiffers
			if changed {
				d.Code = "changed-after-" + c.report.Mode
			} else if derivedField(obj, field) {
				var missing bool
				if err := c.temp.QueryRow(ctx, "SELECT EXISTS(SELECT FROM reconcile_missing WHERE object=$1 AND parent=$2)", obj, d.SourceID).Scan(&missing); err != nil {
					return err
				}
				d.Code = CodeDerivedDiffers
				if missing {
					d.Code = CodeDerivedChildMissing
					// The campaign's opportunity totals sum Amount, so the
					// same missing child explains them (opportunities are
					// compared before campaigns).
					if obj == "Opportunity" {
						if err := c.markMissing(ctx, "Campaign", r); err != nil {
							return err
						}
					}
				}
			}
			d.Fields = []string{field}
			if err := c.add(ctx, obj, d, false); err != nil {
				return err
			}
		}
		if len(conflicts) > 0 {
			d.Code, d.Fields = CodeDeltaConflictKept, conflicts
			if err := c.add(ctx, obj, d, false); err != nil {
				return err
			}
		}
	}
	if obj == "Attachment" || obj == "ContentVersion" {
		bad, err := c.file(ctx, ops, r, live)
		if err != nil {
			return err
		}
		if bad {
			equal = false
			d.Code, d.Fields = CodeFileDiffers, nil
			if err = c.add(ctx, obj, d, false); err != nil {
				return err
			}
		}
	}
	if equal {
		o.Matched++
		_, err := c.temp.Exec(ctx, "INSERT INTO reconcile_hashes VALUES($1)", hash)
		return err
	}
	o.Differs++
	return nil
}

// EachOutcome holds its reader open during callbacks. Buffer one batch at a
// time and copy it into the scratch transaction on a separate connection.
func (c *objectCheck) collectOutcomes(ctx context.Context, source *layer) error {
	reader, err := c.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer reader.Rollback(context.WithoutCancel(ctx))
	if _, err = reader.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", c.o.Tenant); err != nil {
		return err
	}
	var batch [][]any
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		_, err := c.temp.CopyFrom(ctx, pgx.Identifier{"reconcile_outcomes"}, []string{"row_no", "source_id", "code", "fields", "current_run"}, pgx.CopyFromRows(batch))
		batch = batch[:0]
		return err
	}
	for _, id := range source.own {
		err = load.EachOutcome(ctx, reader, []string{id}, c.obj.Name, func(v load.RowOutcome) error {
			batch = append(batch, []any{v.Row, v.SourceID, v.Code, v.Fields, id == source.runID})
			if len(batch) >= c.o.Chunk {
				return flush()
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return flush()
}

func (c *objectCheck) absent(ctx context.Context, r inputRow, d Difference, binned bool) error {
	var code string
	var fields []string
	// The loader omits source_id when it cannot normalize the input ID.
	// A different, valid ID at that row number cannot inherit the refusal.
	_, idErr := recordid.Normalize("", fieldCell(c.header, r.cells, "Id"))
	err := c.temp.QueryRow(ctx, `SELECT code,fields FROM reconcile_outcomes WHERE row_no=$1 AND
            ((source_id<>'' AND source_id=$2) OR (source_id='' AND current_run AND $3)) ORDER BY current_run DESC,(source_id<>'') DESC,code LIMIT 1`, r.n, d.SourceID, idErr != nil).Scan(&code, &fields)
	found := err == nil
	if !found && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	switch {
	case found:
		d.Code, d.Fields = code, fields
	case c.run != nil && c.obj.Table == "":
		// The dry run reported the object, and the load left it out.
		d.Code = CodeObjectAbsent
	case truth(fieldCell(c.header, r.cells, "IsDeleted")):
		d.Code = CodeSourceDeleted
	case binned:
		d.Code = "deleted-after-" + c.report.Mode
	default:
		d.Code = CodeRecordMissing
	}
	if found || Explained(d.Code) {
		var parentObject string
		switch c.obj.Name {
		case "OpportunityLineItem":
			parentObject = "Opportunity"
		case "QuoteLineItem":
			parentObject = "Quote"
		case "CampaignMember", "Opportunity":
			parentObject = "Campaign"
		}
		if parentObject != "" {
			if err := c.markMissing(ctx, parentObject, r); err != nil {
				return err
			}
		}
	}
	return c.add(ctx, c.obj.Name, d, found)
}

// markMissing records that the row's parent lacks an explained child, so the
// parent's derived differences are derived-child-missing.
func (c *objectCheck) markMissing(ctx context.Context, parentObject string, r inputRow) error {
	parent := sourceKey(fieldCell(c.header, r.cells, parentObject+"Id"))
	if parent == "" {
		return nil
	}
	_, err := c.temp.Exec(ctx, "INSERT INTO reconcile_missing VALUES($1,$2) ON CONFLICT DO NOTHING", parentObject, parent)
	return err
}
