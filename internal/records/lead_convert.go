package records

import (
	"context"
	"errors"
	"maps"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/soql"
)

// LeadConvert holds the documented lead conversion arguments (Plan 37).
type LeadConvert struct {
	LeadID, ConvertedStatus                     string
	AccountID, ContactID                        string
	OpportunityID, OpportunityName              string
	OwnerID                                     string
	DoNotCreateOpportunity, OverwriteLeadSource bool
}

// LeadConvertResult names the records a lead became. OpportunityID is empty
// when no opportunity was asked for.
type LeadConvertResult struct{ LeadID, AccountID, ContactID, OpportunityID string }

// maxOpportunityName is the documented limit of the opportunityName argument;
// the field itself holds more.
const maxOpportunityName = 80

// conversionLock serializes the writers of a row but leaves the foreign key
// checks of others alone. A plain FOR UPDATE would block those, and then a
// writer that holds the next row could deadlock with the conversion. A custom
// lookup may point to a lead, too.
const conversionLock = " FOR NO KEY UPDATE"

// conversion carries one ConvertLead call.
type conversion struct {
	db     database
	p      Principal
	in     LeadConvert
	now    time.Time
	lead   Object
	values map[string]any // the locked lead row
	owner  string         // owner of new records; empty uses the default owner
}

// ConvertLead turns a lead into an account, a contact and, unless declined, an
// opportunity. Everything happens in one savepoint: a failure leaves nothing.
// Locks are taken in the order lead, account, contact, opportunity.
func (t *Tx) ConvertLead(ctx context.Context, in LeadConvert, now time.Time) (LeadConvertResult, error) {
	tx, err := t.db.Begin(ctx)
	if err != nil {
		return LeadConvertResult{}, dbError(err)
	}
	defer tx.Rollback(ctx)
	c := &conversion{db: tx, p: t.principal, in: in, now: now}
	out, err := c.run(ctx)
	if err != nil {
		return LeadConvertResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return LeadConvertResult{}, dbError(err)
	}
	return out, nil
}

func (c *conversion) run(ctx context.Context) (LeadConvertResult, error) {
	var out LeadConvertResult
	if err := c.permitted(); err != nil {
		return out, err
	}
	if err := c.arguments(ctx); err != nil {
		return out, err
	}
	if err := c.lockLead(ctx); err != nil {
		return out, err
	}
	account, err := c.account(ctx)
	if err != nil {
		return out, err
	}
	contact, err := c.contact(ctx, account)
	if err != nil {
		return out, err
	}
	opportunity := ""
	if !c.in.DoNotCreateOpportunity {
		if opportunity, err = c.opportunity(ctx, account); err != nil {
			return out, err
		}
		if err = c.contactRole(ctx, opportunity, contact); err != nil {
			return out, err
		}
	}
	today, err := c.today(ctx)
	if err != nil {
		return out, err
	}
	extra := map[string]any{"status": c.in.ConvertedStatus, "is_converted": true, "converted_date": today,
		"converted_account_id": account, "converted_contact_id": contact}
	if opportunity != "" {
		extra["converted_opportunity_id"] = opportunity
	}
	// Past the Lead hook, which refuses a converted status.
	if err = updateRecord(ctx, c.db, c.p, "Lead", c.in.LeadID, nil, extra); err != nil {
		return out, err
	}
	return LeadConvertResult{LeadID: c.in.LeadID, AccountID: account, ContactID: contact, OpportunityID: opportunity}, nil
}

// permitted checks the object permissions and Convert Leads (D37-02).
func (c *conversion) permitted() error {
	lead, err := writeAccess(c.p, "Lead", "update", nil)
	if err != nil {
		return err
	}
	c.lead = lead
	if !c.p.Perms.System().ConvertLeads {
		return errInsufficientAccess
	}
	objects := []string{"Account", "Contact"}
	if !c.in.DoNotCreateOpportunity {
		objects = append(objects, "Opportunity")
	}
	for _, name := range objects {
		if a := c.p.Perms.Object(name); !a.Create || !a.Edit {
			return errInsufficientAccess
		}
	}
	return nil
}

// arguments normalizes the IDs and applies the documented combinations.
func (c *conversion) arguments(ctx context.Context) error {
	in := &c.in
	id, err := normalizeID(c.p, "Lead", in.LeadID)
	if err != nil {
		return dbError(pgx.ErrNoRows)
	}
	in.LeadID = id
	for _, a := range []struct {
		name, object string
		value        *string
	}{{"accountId", "Account", &in.AccountID}, {"contactId", "Contact", &in.ContactID}, {"opportunityId", "Opportunity", &in.OpportunityID}, {"ownerId", "User", &in.OwnerID}} {
		if *a.value == "" {
			continue
		}
		if *a.value, err = normalizeID(c.p, a.object, *a.value); err != nil {
			return fieldProblem("MALFORMED_ID", "Invalid ID in "+a.name, a.name)
		}
	}
	conflict := func(message, name string) error { return fieldProblem(integrityCode, message, name) }
	switch {
	case in.ConvertedStatus == "":
		return fieldProblem("REQUIRED_FIELD_MISSING", "convertedStatus is required", "convertedStatus")
	case in.ContactID != "" && in.AccountID == "":
		return conflict("contactId needs accountId", "contactId")
	case in.OpportunityID != "" && in.AccountID == "":
		return conflict("opportunityId needs accountId", "opportunityId")
	case in.OpportunityID != "" && in.OpportunityName != "":
		return conflict("opportunityId and opportunityName exclude each other", "opportunityName")
	case in.DoNotCreateOpportunity && in.OpportunityID != "":
		return conflict("opportunityId must be empty with doNotCreateOpportunity", "opportunityId")
	case in.DoNotCreateOpportunity && in.OpportunityName != "":
		return conflict("opportunityName must be empty with doNotCreateOpportunity", "opportunityName")
	case in.OverwriteLeadSource && in.ContactID == "":
		return conflict("overwriteLeadSource needs contactId", "overwriteLeadSource")
	case utf8.RuneCountInString(in.OpportunityName) > maxOpportunityName:
		return fieldProblem("STRING_TOO_LONG", "opportunityName holds at most 80 characters", "opportunityName")
	}
	// The database refuses text such as a NUL character, which no status has.
	converted := fieldtype.ValidText(in.ConvertedStatus, 255)
	if converted {
		if converted, err = convertedLeadStatus(ctx, c.db, c.p, in.ConvertedStatus); err != nil {
			return err
		}
	}
	if !converted {
		return conflict("convertedStatus must be a lead status for converted leads", "convertedStatus")
	}
	return nil
}

// lockLead checks access, locks the lead and checks again: the owner may have
// changed while this call waited for the lock.
func (c *conversion) lockLead(ctx context.Context) error {
	if err := requireAccess(ctx, c.db, c.p, c.lead, c.in.LeadID, soql.LevelEdit); err != nil {
		return err
	}
	values, err := storedRow(ctx, c.db, c.p, c.lead, c.in.LeadID, conversionLock)
	if err != nil {
		return err
	}
	if err = requireAccess(ctx, c.db, c.p, c.lead, c.in.LeadID, soql.LevelEdit); err != nil {
		return err
	}
	if values["IsConverted"] == true {
		return invalid("CANNOT_UPDATE_CONVERTED_LEAD", "The lead is already converted.")
	}
	c.values = values
	if c.owner = c.in.OwnerID; c.owner == "" {
		c.owner, _ = values["OwnerId"].(string)
	}
	return nil
}

func (c *conversion) account(ctx context.Context) (string, error) {
	if c.in.AccountID != "" {
		o, row, err := c.existing(ctx, "Account", "accountId", c.in.AccountID, "")
		if err != nil {
			return "", err
		}
		return c.in.AccountID, c.fill(ctx, o, c.in.AccountID, leadAccountMap, row, false)
	}
	return c.create(ctx, "Account", leadAccountMap, map[string]any{"Name": c.values["Company"]}, nil)
}

func (c *conversion) contact(ctx context.Context, account string) (string, error) {
	if c.in.ContactID != "" {
		o, row, err := c.existing(ctx, "Contact", "contactId", c.in.ContactID, account)
		if err != nil {
			return "", err
		}
		return c.in.ContactID, c.fill(ctx, o, c.in.ContactID, leadContactMap, row, c.in.OverwriteLeadSource)
	}
	return c.create(ctx, "Contact", leadContactMap, map[string]any{"LastName": c.values["LastName"]}, map[string]any{"AccountId": account})
}

func (c *conversion) opportunity(ctx context.Context, account string) (string, error) {
	if c.in.OpportunityID != "" {
		o, row, err := c.existing(ctx, "Opportunity", "opportunityId", c.in.OpportunityID, account)
		if err != nil {
			return "", err
		}
		return c.in.OpportunityID, c.fill(ctx, o, c.in.OpportunityID, leadOpportunityMap, row, false)
	}
	var stage string
	if err := c.db.QueryRow(ctx, "SELECT api_name FROM sc_setup.opportunity_stages WHERE tenant_id=$1 AND is_active ORDER BY sort_order LIMIT 1", c.p.Tenant).Scan(&stage); errors.Is(err, pgx.ErrNoRows) {
		return "", problem(500, "SERVER_UNAVAILABLE", "No active opportunity stage")
	} else if err != nil {
		return "", dbError(err)
	}
	today, err := c.today(ctx)
	if err != nil {
		return "", err
	}
	name := any(c.in.OpportunityName)
	if c.in.OpportunityName == "" {
		name = c.values["Company"]
	}
	return c.create(ctx, "Opportunity", leadOpportunityMap,
		map[string]any{"Name": name, "StageName": stage, "CloseDate": quarterEnd(today).Format(time.DateOnly)}, map[string]any{"AccountId": account})
}

// create writes a new record. The caller's permissions cover the mapped
// values. links are system-written: each names a record that this conversion
// created, or that existing checked. So a caller without Edit on a lookup still
// gets linked records, also when the new owner's privacy hides them from the
// caller (D37-06).
func (c *conversion) create(ctx context.Context, object string, mapping []fieldMap, fixed, links map[string]any) (string, error) {
	o, err := c.p.Catalog.Object(object)
	if err != nil {
		return "", err
	}
	data := mappedValues(c.p, c.lead, c.values, o, mapping, nil)
	maps.Copy(data, fixed)
	if c.owner != "" {
		data["OwnerId"] = c.owner
	}
	if _, err = writeAccess(c.p, object, "create", data); err != nil {
		return "", err
	}
	if err = ownerOnCreate(ctx, c.db, c.p, o, data); err != nil {
		return "", err
	}
	return hookCreateWith(ctx, c.db, c.p, o.Name, data, links)
}

// existing checks that the caller can edit a record they named, locks it and
// returns its values. A record they can't read, and one that does not belong
// to account, answer like an unknown ID.
func (c *conversion) existing(ctx context.Context, object, argument, id, account string) (Object, map[string]any, error) {
	unknown := func() error {
		return fieldProblem("INVALID_CROSS_REFERENCE_KEY", "Record in "+argument+" is unavailable", argument)
	}
	o, err := c.p.Catalog.Object(object)
	if err != nil {
		return o, nil, err
	}
	access := func() error {
		read, edit, err := recordAccess(ctx, c.db, c.p, o, id, soql.LevelEdit)
		switch {
		case err != nil:
			return err
		case !read:
			return unknown()
		case !edit:
			return errInsufficientAccess
		}
		return nil
	}
	if err = access(); err != nil {
		return o, nil, err
	}
	row, err := storedRow(ctx, c.db, c.p, o, id, conversionLock)
	var api *APIError
	if errors.As(err, &api) && api.Code == "NOT_FOUND" {
		err = unknown() // deleted since the access check
	}
	if err != nil {
		return o, nil, err
	}
	// Ownership may have changed before the lock was granted.
	if err = access(); err != nil {
		return o, nil, err
	}
	if account != "" && row["AccountId"] != account {
		return o, nil, unknown()
	}
	return o, row, nil
}

// fill writes mapped values into the empty fields of an existing record.
func (c *conversion) fill(ctx context.Context, o Object, id string, mapping []fieldMap, row map[string]any, overwriteSource bool) error {
	if overwriteSource {
		row = maps.Clone(row)
		row["LeadSource"] = nil
	}
	data := mappedValues(c.p, c.lead, c.values, o, mapping, row)
	if len(data) == 0 {
		return nil
	}
	return update(ctx, c.db, c.p, o.Name, id, data)
}

// contactRole links the contact to the opportunity unless a role already does.
// It is a system step: both records are checked or created by this conversion,
// so it needs no permission on OpportunityContactRole. The opportunity is locked
// or new, which serializes it with other writers of its roles. A role becomes
// primary only when there is none, so no other role changes.
func (c *conversion) contactRole(ctx context.Context, opportunity, contact string) error {
	var linked, primary bool
	if err := c.db.QueryRow(ctx, `SELECT coalesce(bool_or(contact_id=$3),false),coalesce(bool_or(is_primary),false)
 FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2`, c.p.Tenant, opportunity, contact).Scan(&linked, &primary); err != nil {
		return dbError(err)
	}
	if linked {
		return nil
	}
	o, err := c.p.Catalog.Object("OpportunityContactRole")
	if err != nil {
		return err
	}
	values := map[string]any{}
	applyDefaults(o, values) // a tenant's custom fields may have defaults
	maps.Copy(values, map[string]any{"OpportunityId": opportunity, "ContactId": contact, "IsPrimary": !primary})
	_, err = insertSystemRecord(ctx, c.db, c.p, o, values)
	return err
}

// today is the current date in the organization's time zone.
func (c *conversion) today(ctx context.Context) (time.Time, error) {
	var zone string
	if err := c.db.QueryRow(ctx, "SELECT time_zone_sid_key FROM sc_catalog.settings WHERE tenant_id=$1", c.p.Tenant).Scan(&zone); err != nil {
		return time.Time{}, dbError(err)
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, dbError(err)
	}
	y, m, d := c.now.In(location).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), nil
}
