package records

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/soql"
)

type ConvertRequest struct {
	LeadID, ConvertedStatus, AccountID, ContactID, OpportunityName, OwnerID string
	DoNotCreateOpportunity, OverwriteLeadSource                             bool
}
type ConvertResult struct {
	LeadID, AccountID, ContactID string
	OpportunityID                *string
}

// ConvertLead runs in the caller's transaction. The caller must return any
// error to its transaction boundary so all conversion writes roll back.
func (t *Tx) ConvertLead(ctx context.Context, req ConvertRequest) (ConvertResult, error) {
	result, err := t.convertLead(ctx, req)
	if err != nil {
		return ConvertResult{}, err
	}
	return result, nil
}

func (t *Tx) convertLead(ctx context.Context, req ConvertRequest) (ConvertResult, error) {
	ctx = withoutDefaultFormulas(withoutRules(ctx))
	var result ConvertResult
	p := t.principal
	if !p.Perms.System().ConvertLeads {
		return result, problem(403, "INSUFFICIENT_ACCESS", "You don't have permission to convert leads.")
	}
	// Input validation precedes all writes, including any read-view tracking.
	if req.ConvertedStatus == "" {
		return result, fieldProblem("REQUIRED_FIELD_MISSING", "convertedStatus is required.", "Status")
	}
	var valid bool
	if err := t.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.lead_statuses WHERE tenant_id=$1 AND api_name=$2 AND is_active AND is_converted)`, p.Tenant, req.ConvertedStatus).Scan(&valid); err != nil {
		return result, dbError(err)
	}
	if !valid {
		return result, fieldProblem("INVALID_STATUS", "invalid convertedStatus: "+req.ConvertedStatus, "Status")
	}
	if req.ContactID != "" && req.AccountID == "" {
		return result, fieldProblem("REQUIRED_FIELD_MISSING", "accountId must be specified if contactId is not null", "Id")
	}
	leadObject, err := t.catalog.Object("Lead")
	if err != nil || !Readable(p, "Lead") {
		return result, errObjectNotFound
	}
	id, err := normalizeID(p, "Lead", req.LeadID)
	if err != nil {
		return result, dbError(pgx.ErrNoRows)
	}
	if err = requireAccess(ctx, t.db, p, leadObject, id, soql.LevelEdit); err != nil {
		return result, err
	}
	if !p.Perms.Object("Lead").Edit {
		return result, errInsufficientAccess
	}
	// Lock before reading or creating targets. A concurrent converter sees
	// the winner's committed is_converted after waiting for this row lock.
	if err = lockUnconvertedLead(ctx, t.db, p, id, "This lead was already converted."); err != nil {
		return result, err
	}
	if err = checkApprovalLock(ctx, t.db, p, leadObject, id); err != nil {
		return result, err
	}
	lead, err := t.Read(ctx, "Lead", id)
	if err != nil {
		return result, err
	}
	result.LeadID = id
	if req.AccountID != "" {
		result.AccountID, err = t.conversionTarget(ctx, "Account", req.AccountID, false)
	} else {
		data := t.mappedLead("Account", lead)
		// A field hidden by FLS must not turn a business lead into a person.
		var blankCompany bool
		if t.catalog.PersonAccounts {
			if err = t.db.QueryRow(ctx, "SELECT company IS NULL FROM public.leads WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&blankCompany); err != nil {
				return result, dbError(err)
			}
		}
		if blankCompany {
			types, e := customRecordTypes(ctx, t.db, p, "Account")
			if e != nil {
				return result, e
			}
			data = t.mappedPersonLead(lead)
			for _, rt := range types {
				if rt.Available && rt.Person {
					data["RecordTypeId"] = rt.RecordTypeID
					break
				}
			}
			if data["RecordTypeId"] == nil {
				return result, fieldProblem("INVALID_CROSS_REFERENCE_KEY", "No person record type is available.", "RecordTypeId")
			}
		}
		result.AccountID, err = createWithMask(t.loadContext(ctx), t.db, t.principal, maskLeadConvert, "Account", t.conversionFields("Account", data))
	}
	if err != nil {
		return result, err
	}
	var personContact string
	if t.catalog.PersonAccounts {
		if err = t.db.QueryRow(ctx, "SELECT coalesce(person_contact_id,'') FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, result.AccountID).Scan(&personContact); err != nil {
			return result, dbError(err)
		}
	}
	if req.ContactID != "" {
		result.ContactID, err = t.conversionTarget(ctx, "Contact", req.ContactID, true)
		if err != nil {
			return result, err
		}
		var account *string
		if err = t.db.QueryRow(ctx, "SELECT account_id FROM public.contacts WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, result.ContactID).Scan(&account); err != nil {
			return result, dbError(err)
		}
		if account == nil || *account != result.AccountID || (personContact != "" && personContact != result.ContactID) {
			return result, invalid("INVALID_ID_FIELD", "We can't convert the lead because the contact isn't associated with the account.")
		}
	} else if personContact != "" {
		result.ContactID = personContact
		// A person account made by this conversion keeps the Lead's opt-out;
		// an existing one keeps its own, as an existing Contact does.
		if req.AccountID == "" {
			if err = t.copyOptOut(ctx, id, personContact); err != nil {
				return result, err
			}
		}
	} else {
		data := t.mappedLead("Contact", lead)
		data["AccountId"] = result.AccountID
		result.ContactID, err = createWithMask(t.loadContext(ctx), t.db, t.principal, maskLeadConvert, "Contact", t.conversionFields("Contact", data))
		if err != nil {
			return result, err
		}
		if err = t.copyOptOut(ctx, id, result.ContactID); err != nil {
			return result, err
		}
	}
	campaigns, err := t.leadCampaigns(ctx, id)
	if err != nil {
		return result, err
	}
	if !req.DoNotCreateOpportunity {
		data := t.mappedLead("Opportunity", lead)
		campaign, err := t.readableConversionCampaign(ctx, campaigns)
		if err != nil {
			return result, err
		}
		if company, _ := data["Name"].(string); t.catalog.PersonAccounts && strings.TrimSpace(company) == "" {
			data["Name"] = personName(lead)
		}
		if req.OpportunityName != "" {
			data["Name"] = req.OpportunityName
		}
		// OpportunityStage has no default flag; first active open stage wins.
		var stage string
		if err = t.db.QueryRow(ctx, `SELECT api_name FROM sc_setup.opportunity_stages WHERE tenant_id=$1 AND is_active AND NOT is_closed ORDER BY sort_order NULLS LAST,api_name LIMIT 1`, p.Tenant).Scan(&stage); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return result, fieldProblem("FIELD_INTEGRITY_EXCEPTION", "No open opportunity stage is available.", "StageName")
			}
			return result, dbError(err)
		}
		now := time.Now().UTC()
		data["CloseDate"] = time.Date(now.Year(), (now.Month()-1)/3*3+4, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		data["StageName"], data["AccountId"] = stage, result.AccountID
		createCtx := context.WithValue(ctx, conversionRecountKey{}, campaign)
		opportunity, err := createWithMask(t.loadContext(createCtx), t.db, t.principal, maskLeadConvert, "Opportunity", t.conversionFields("Opportunity", data))
		if err != nil {
			return result, err
		}
		result.OpportunityID = &opportunity
		_, err = createWithMask(t.loadContext(ctx), t.db, t.principal, maskLeadConvert, "OpportunityContactRole", t.conversionFields("OpportunityContactRole", map[string]any{"OpportunityId": opportunity, "ContactId": result.ContactID, "IsPrimary": true}))
		if err != nil {
			return result, err
		}
	}
	if err := t.moveConversionMembers(ctx, id, result.ContactID); err != nil {
		return result, err
	}
	// Ignore OverwriteLeadSource for person accounts because their Contact is managed by the Account.
	if req.ContactID != "" && personContact == "" && req.OverwriteLeadSource {
		if err := t.overwriteContactLeadSource(ctx, result.ContactID, lead); err != nil {
			return result, err
		}
	}
	// Finish dependent writes while the caller can still see the new parents.
	if req.OwnerID != "" && req.OwnerID != p.User {
		owner := map[string]any{"OwnerId": req.OwnerID}
		if result.OpportunityID != nil {
			if err := updateWithMask(t.loadContext(ctx), t.db, t.principal, maskLeadConvert, "Opportunity", *result.OpportunityID, owner); err != nil {
				return result, err
			}
		}
		if req.ContactID == "" && personContact == "" {
			if err := updateWithMask(t.loadContext(ctx), t.db, t.principal, maskLeadConvert, "Contact", result.ContactID, owner); err != nil {
				return result, err
			}
		}
		// Transferring an Account also moves its caller-owned Contacts.
		if req.AccountID == "" {
			if err := updateWithMask(t.loadContext(ctx), t.db, t.principal, maskLeadConvert, "Account", result.AccountID, owner); err != nil {
				return result, err
			}
		}
	}
	opportunityID := ""
	if result.OpportunityID != nil {
		opportunityID = *result.OpportunityID
	}
	if err := moveLeadActivities(ctx, t.db, p, id, result.ContactID, opportunityID, result.AccountID); err != nil {
		return result, err
	}
	if err := markConverted(ctx, t.db, p, id, req.ConvertedStatus, result.AccountID, result.ContactID, result.OpportunityID); err != nil {
		return result, err
	}
	return result, recountCampaigns(ctx, t.db, p, campaigns...)
}

func (t *Tx) conversionTarget(ctx context.Context, object, id string, edit bool) (string, error) {
	o, err := t.catalog.Object(object)
	if err != nil {
		return "", errObjectNotFound
	}
	accessError := func(permission string) error {
		name := "account"
		if object == "Contact" {
			name = "contact"
		}
		return invalid("INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY", "You do not have the required permissions. To continue, you must have the '"+permission+"' permission on the selected "+name+" record.")
	}
	normalized, err := normalizeID(t.principal, object, id)
	if err != nil || !Readable(t.principal, object) {
		return "", accessError("Read")
	}
	read, canEdit, err := recordAccess(ctx, t.db, t.principal, o, normalized, soql.LevelEdit)
	if err != nil {
		return "", err
	}
	if !read {
		return "", accessError("Read")
	}
	if edit && (!canEdit || !t.principal.Perms.Object(object).Edit) {
		return "", accessError("Edit")
	}
	if err = checkApprovalLock(ctx, t.db, t.principal, o, normalized); err != nil {
		return "", err
	}
	return normalized, nil
}

func (t *Tx) overwriteContactLeadSource(ctx context.Context, contactID string, lead map[string]any) error {
	// Read omits unreadable fields; preserve the contact's value in that case.
	source, readable := lead["LeadSource"]
	if !readable {
		return nil
	}
	o, _ := t.catalog.Object("Contact")
	for _, f := range o.Fields {
		if f.Name == "LeadSource" && f.Updateable && t.principal.Perms.FieldEdit("Contact", f) && t.principal.Perms.FieldRead("Contact", f) {
			return updateWithMask(t.loadContext(ctx), t.db, t.principal, maskLeadConvert, "Contact", contactID, map[string]any{"LeadSource": source})
		}
	}
	return nil
}
