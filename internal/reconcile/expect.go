package reconcile

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk"
	"salescompel/internal/fieldtype"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

type Expected struct {
	TargetID    string
	Values      map[string]string
	Rules       map[string]string
	NotCompared []string
}

type Expecter struct {
	object, actor, mode, tenant string
	mapper                      Mapper
	columns                     []load.Column
	id, unit, person            int
	mirrored                    map[string]bool
	personAccount               map[string]bool
	ignored                     []string
}

func NewExpecter(cat metadata.Snapshot, o metadata.Object, header []string, m Mapper, actorID string, mode string) *Expecter {
	cols, id, deleted, _ := load.WrittenColumns(o, header)
	e := &Expecter{tenant: cat.Tenant, object: o.Name, actor: actorID, mode: mode, mapper: m, id: id, unit: -1, person: -1}
	if mode == "load" && cat.PersonAccounts && o.Name == "Contact" {
		e.mirrored = map[string]bool{"AccountId": true, "IsPersonAccount": true}
		for _, pair := range metadata.PersonFieldMap(cat) {
			e.mirrored[pair.Contact] = true
		}
	}
	if mode == "load" && cat.PersonAccounts && o.Name == "Account" {
		e.personAccount = map[string]bool{}
		for _, pair := range metadata.PersonFieldMap(cat) {
			e.personAccount[pair.Account] = true
		}
	}
	written := map[int]bool{}
	for _, c := range cols {
		written[c.Index] = true
	}
	seen := map[string]bool{}
	hasTotal := false
	for i, h := range header {
		name := strings.TrimSpace(h)
		key := strings.ToLower(name)
		if seen[key] || key == "id" {
			continue
		}
		seen[key] = true
		f, err := cat.Field(o.Name, name)
		if err != nil {
			e.ignored = append(e.ignored, name)
			continue
		}
		if mode == "load" && f.Name == "IsPersonAccount" && (o.Name == "Account" || o.Name == "Contact") {
			e.person = i
		} else if mode == "load" && !written[i] && !derivedField(o.Name, f.Name) && !(o.Name == "CampaignMember" && f.Name == "FirstRespondedDate") {
			if i != deleted {
				e.ignored = append(e.ignored, f.Name)
			}
			continue
		}
		e.columns = append(e.columns, load.Column{Index: i, Field: f})
		if mode == "load" && o.Name == "OpportunityLineItem" {
			if f.Name == "UnitPrice" {
				e.unit = i
			}
			if f.Name == "TotalPrice" {
				hasTotal = true
			}
		}
	}
	if e.unit >= 0 && hasTotal {
		e.ignored = append(e.ignored, "TotalPrice")
	}
	return e
}

func derivedField(object, name string) bool {
	switch object {
	case "Campaign":
		switch name {
		case "NumberOfLeads", "NumberOfConvertedLeads", "NumberOfContacts", "NumberOfResponses", "NumberOfOpportunities", "NumberOfWonOpportunities", "AmountAllOpportunities", "AmountWonOpportunities":
			return true
		}
	case "Quote":
		switch name {
		case "LineItemCount", "Subtotal", "Discount", "TotalPrice", "GrandTotal":
			return true
		}
	case "Opportunity":
		return name == "Amount"
	}
	return false
}

func (e *Expecter) Ignored() []string { return slices.Clone(e.ignored) }

func rowCell(cells []string, index int) string {
	if index < 0 || index >= len(cells) {
		return ""
	}
	return cells[index]
}

func (e *Expecter) Expect(ctx context.Context, tx pgx.Tx, cells []string) (Expected, error) {
	r := Expected{Values: map[string]string{}, Rules: map[string]string{}}
	if source := strings.TrimSpace(rowCell(cells, e.id)); source != "" {
		target, obj, _, ok, err := e.mapper.Map(ctx, tx, source)
		if err != nil {
			return Expected{}, err
		}
		if ok && strings.EqualFold(obj, e.object) {
			r.TargetID = target
			r.Values["Id"] = target
			normalized, _ := recordid.Normalize("", source)
			if e.mode == "load" && target != normalized {
				r.Rules["Id"] = CodeIDRemapped
			}
		}
	}
	person := truth(strings.TrimSpace(rowCell(cells, e.person)))
	for _, c := range e.columns {
		f := c.Field
		v := rowCell(cells, c.Index)
		if e.mode == "load" {
			// The hook generates the Contact, including its own audit fields.
			if person && (e.mirrored != nil && !e.mirrored[f.Name] || e.object == "Account" && f.Name == "Name") {
				if e.mirrored != nil && v != "" && load.PersonContactData(f.Name) {
					r.Rules[f.Name] = CodeLoadGap
				}
				r.NotCompared = append(r.NotCompared, f.Name)
				continue
			}
			if person && e.object == "Account" && f.Name == "RecordTypeId" {
				mapped, _, _, _, err := e.mapper.Map(ctx, tx, v)
				if err != nil {
					return Expected{}, err
				}
				typ, err := load.PersonRecordType(ctx, tx, e.tenant, mapped)
				if err != nil {
					return Expected{}, err
				}
				r.Values[f.Name] = typ
				continue
			}
			// A business Account stores no person checkbox: its write drops a
			// false one (records.personAccountBefore), so the row reads empty,
			// or false for one that is never blank (PersonHasOptedOutOfEmail).
			if !person && e.personAccount[f.Name] && f.Kind() == fieldtype.Checkbox && !truth(strings.TrimSpace(v)) {
				r.Values[f.Name] = ""
				if !f.Nillable {
					r.Values[f.Name] = "false"
				}
				continue
			}
			if e.object == "CampaignMember" && f.Name == "FirstRespondedDate" {
				r.Rules[f.Name] = CodeLoadGap
				r.NotCompared = append(r.NotCompared, f.Name)
				continue
			}
			if v == "" && e.defaulted(f.Name) || f.Name == "TotalPrice" && rowCell(cells, e.unit) != "" {
				r.NotCompared = append(r.NotCompared, f.Name)
				continue
			}
			if len(f.ReferenceTo) > 0 || isUserField(f.Name) {
				if err := e.reference(ctx, tx, &r, f, v); err != nil {
					return Expected{}, err
				}
				// A business Account without a mapped type gets the load actor's default.
				if e.object == "Account" && e.person >= 0 && f.Name == "RecordTypeId" && r.Values[f.Name] == "" {
					_, def, err := records.AvailableRecordTypes(ctx, tx, e.tenant, e.actor, e.object)
					if err != nil {
						return Expected{}, err
					}
					r.Values[f.Name] = def
				}
				continue
			}
		}
		value, set, fault := bulk.CellToValue(f, v, "insert")
		if fault != nil || !set {
			continue
		}
		if e.mode == "load" && v == "" {
			value, _ = records.CreateDefault(f)
		}
		canonical, err := Canonical(f, value)
		if err != nil {
			r.NotCompared = append(r.NotCompared, f.Name)
			continue
		}
		r.Values[f.Name] = canonical
	}
	return r, nil
}

func (e *Expecter) defaulted(name string) bool {
	switch name {
	case "CreatedDate", "LastModifiedDate":
		return true
	case "Probability", "ForecastCategoryName", "IsClosed", "IsWon":
		return e.object == "Opportunity"
	}
	return false
}

func isUserField(name string) bool {
	return name == "OwnerId" || name == "CreatedById" || name == "LastModifiedById"
}

func (e *Expecter) reference(ctx context.Context, tx pgx.Tx, r *Expected, f metadata.Field, source string) error {
	target, obj, alias, ok, err := e.mapper.Map(ctx, tx, source)
	if err != nil {
		return err
	}
	if ok && (len(f.ReferenceTo) == 0 || slices.ContainsFunc(f.ReferenceTo, func(allowed string) bool { return strings.EqualFold(allowed, obj) })) {
		r.Values[f.Name] = target
		if alias && isUserField(f.Name) {
			switch {
			case f.Name != "OwnerId":
				r.Rules[f.Name] = CodeAuditUserSubstituted
			case strings.HasPrefix(source, "00G"):
				r.Rules[f.Name] = CodeOwnerQueueMapped
			default:
				r.Rules[f.Name] = CodeUserSkipped
			}
		}
		return nil
	}
	switch {
	case isUserField(f.Name):
		r.Values[f.Name] = e.actor
		if f.Name == "OwnerId" {
			r.Rules[f.Name] = CodeOwnerSubstituted
		} else {
			r.Rules[f.Name] = CodeAuditUserSubstituted
		}
	case source == "":
		r.Values[f.Name] = ""
	case f.Nillable:
		r.Values[f.Name] = ""
		r.Rules[f.Name] = CodeReferenceUnresolved
	}
	return nil
}
