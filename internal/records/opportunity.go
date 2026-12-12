package records

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/recordid"
	"salescompel/internal/soql"
)

func init() {
	registerHook("Opportunity", Hook{Before: withoutExtra(opportunityBefore), After: opportunityAfter, BeforeDelete: opportunityBeforeDelete, AfterDelete: recountCampaignDelete, ValidationError: opportunityValidationError, Load: LoadDefer})
	registerHook("OpportunityContactRole", Hook{Before: withoutExtra(contactRoleBefore), After: contactRoleAfter, Load: LoadKeep})
}

// withoutExtra adapts a Before that writes no column outside the catalog.
func withoutExtra(before func(context.Context, database, Principal, string, string, map[string]any) error) func(context.Context, database, Principal, string, string, map[string]any, map[string]any) error {
	return func(ctx context.Context, db database, p Principal, op, id string, data, _ map[string]any) error {
		return before(ctx, db, p, op, id, data)
	}
}

// Numeric precision validation precedes the hook; preserve the observed
// Probability range response for values that also overflow catalog precision.
func opportunityValidationError(_ map[string]any, err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Code == "NUMBER_OUTSIDE_VALID_RANGE" && len(api.Fields) == 1 && api.Fields[0] == "Probability" {
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Probability must be between 0 and 100: Probability (%)", "Probability")
	}
	return err
}

// opportunityPricing checks a sent price book, and keeps Amount and the price
// book while the opportunity has line items.
func opportunityPricing(ctx context.Context, db database, p Principal, op, id string, data map[string]any) error {
	_, amountSent := data["Amount"]
	_, bookSent := data["Pricebook2Id"]
	book, _ := data["Pricebook2Id"].(string)
	stored := ""
	locked := op == "update" && (amountSent || bookSent)
	if locked {
		// The lock makes a concurrent first line visible to the search below,
		// or makes its write wait for this one.
		var syncing bool
		if err := db.QueryRow(ctx, "SELECT coalesce(pricebook2_id,''),synced_quote_id IS NOT NULL FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, id).Scan(&stored, &syncing); err != nil {
			return dbError(err)
		}
		if syncing && bookSent && stored != book {
			return lineProblem("The price book cannot change while a quote is syncing", "Pricebook2Id")
		}
	}
	if book != "" {
		if err := checkPricebook(ctx, db, p, book, book != stored); err != nil {
			return err
		}
	}
	if !locked {
		return nil
	}
	var lines bool
	if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2)", p.Tenant, id).Scan(&lines); err != nil {
		return dbError(err)
	}
	if !lines {
		return nil
	}
	if bookSent && book != stored {
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "The price book cannot change while the opportunity has products", "Pricebook2Id")
	}
	delete(data, "Amount")
	return nil
}

// opportunityBeforeDelete orders locks shared with pricing, moves and Contact deletes.
func opportunityBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	if err := lockOpportunity(ctx, db, p, id, true); err != nil {
		return err
	}
	if err := lockOpportunityLines(ctx, db, p, id); err != nil {
		return err
	}
	// The generic cascade walks one level at a time. Lock direct and
	// Quote-linked activities together so both levels follow the move order.
	if _, err := db.Exec(ctx, "SELECT id FROM public.quotes WHERE tenant_id=$1 AND opportunity_id=$2 ORDER BY id FOR UPDATE", p.Tenant, id); err != nil {
		return dbError(err)
	}
	// Contact's cascade locks shared rows in object-name order, then ID order.
	for _, child := range []struct{ table, match string }{
		{"public.events", opportunityActivityMatch},
		{"public.opportunity_contact_roles", "opportunity_id=$2"},
		{"public.tasks", opportunityActivityMatch},
	} {
		if _, err := db.Exec(ctx, "SELECT id FROM "+child.table+" WHERE tenant_id=$1 AND "+child.match+" ORDER BY id FOR UPDATE", p.Tenant, id); err != nil {
			return dbError(err)
		}
	}
	return nil
}

func opportunityBefore(ctx context.Context, db database, p Principal, op, id string, data map[string]any) error {
	if campaign, _ := ctx.Value(conversionRecountKey{}).(string); op == "create" && campaign != "" {
		data["CampaignId"] = campaign
	}
	if err := validateSyncedQuote(ctx, db, p, id, data); err != nil {
		return err
	}
	if err := opportunityPricing(ctx, db, p, op, id, data); err != nil {
		return err
	}
	// Validate uses the same decimal coercion before this hook. Null/empty stay nullable.
	if v := data["Probability"]; v != nil && v != "" {
		text, err := fieldtype.Decimal(v, 3, 0)
		if err != nil {
			return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Probability must be between 0 and 100: Probability (%)", "Probability")
		}
		number, _ := strconv.Atoi(text)
		if number < 0 || number > 100 {
			return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Probability must be between 0 and 100: Probability (%)", "Probability")
		}
	}
	stage, present := data["StageName"]
	if !present {
		return nil
	}
	var closed, won bool
	var probability int
	category := "Omitted"
	err := db.QueryRow(ctx, `SELECT is_closed,is_won,COALESCE(default_probability,0)::int,forecast_category_name
 FROM sc_setup.opportunity_stages WHERE tenant_id=$1 AND api_name=$2`, p.Tenant, stage).Scan(&closed, &won, &probability, &category)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return dbError(err)
	}
	// A load keeps the source's stage-derived values and fills only blanks.
	for name, value := range map[string]any{"IsClosed": closed, "IsWon": won, "ForecastCategoryName": category} {
		if !p.Load || blankValue(data[name]) {
			data[name] = value
		}
	}
	if v, supplied := data["Probability"]; supplied && !(p.Load && blankValue(v)) {
		return nil
	}
	if op == "update" {
		var stored string
		if err = db.QueryRow(ctx, "SELECT stage_name FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, id).Scan(&stored); err != nil {
			return dbError(err)
		}
		if stage == stored {
			return nil
		}
	}
	data["Probability"] = strconv.Itoa(probability)
	return nil
}

var opportunityTracked = []string{"StageName", "Amount", "Probability", "CloseDate", "ForecastCategoryName"}
var historyCategories = map[string]string{"Pipeline": "Pipeline", "Best Case": "BestCase", "Commit": "Forecast", "Closed": "Closed", "Omitted": "Omitted"}

// historyCategory rejects corrupt/unrecognized setup data instead of silently
// persisting a category outside the D38-06 snapshot encoding.
func historyCategory(category string) (string, error) {
	code, ok := historyCategories[category]
	if !ok {
		return "", problem(500, "SERVER_UNAVAILABLE", "Unknown forecast category")
	}
	return code, nil
}

// renameOpportunityLines rebuilds the line names. The names are read in a
// statement after the locks, as in productAfter.
func renameOpportunityLines(ctx context.Context, db database, p Principal, id string) error {
	if err := lockOpportunityLines(ctx, db, p, id); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `UPDATE public.opportunity_line_items l SET name=o.name||' '||pr.name,system_modstamp=now()
		FROM public.products pr,public.opportunities o WHERE l.tenant_id=$1 AND l.opportunity_id=$2
		AND pr.tenant_id=l.tenant_id AND pr.id=l.product2_id AND o.tenant_id=l.tenant_id AND o.id=l.opportunity_id`, p.Tenant, id)
	return dbError(err)
}

func opportunityAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if op == "update" && before["AccountId"] != data["AccountId"] {
		if _, err := db.Exec(ctx, "UPDATE public.quotes SET account_id=$3,system_modstamp=now() WHERE tenant_id=$1 AND id IN (SELECT id FROM public.quotes WHERE tenant_id=$1 AND opportunity_id=$2 ORDER BY id FOR NO KEY UPDATE)", p.Tenant, id, data["AccountId"]); err != nil {
			return dbError(err)
		}
		if err := syncActivityAccounts(ctx, db, p, id); err != nil {
			return err
		}
	}
	if op == "update" && before["SyncedQuoteId"] != data["SyncedQuoteId"] && p.Load {
		// Both sides' lines load as data: keep the link, mirror nothing.
		if err := loadQuoteSyncLink(ctx, db, p, id, data["SyncedQuoteId"]); err != nil {
			return err
		}
	} else if op == "update" && before["SyncedQuoteId"] != data["SyncedQuoteId"] {
		if err := stopQuoteSync(ctx, db, p, id); err != nil {
			return err
		}
		if q, ok := data["SyncedQuoteId"].(string); ok {
			if err := startQuoteSync(ctx, db, p, id, q); err != nil {
				return err
			}
		}
	}
	if op == "update" && before["Name"] != data["Name"] {
		if err := renameOpportunityLines(ctx, db, p, id); err != nil {
			return err
		}
	}
	campaignChanged := before["CampaignId"] != data["CampaignId"] || before["Amount"] != data["Amount"] || before["IsWon"] != data["IsWon"]
	// Conversion recounts the selected campaign after the membership moves and the lead is marked converted.
	if campaignChanged && ctx.Value(conversionRecountKey{}) == nil {
		old, _ := before["CampaignId"].(string)
		current, _ := data["CampaignId"].(string)
		if !deferDerived(ctx, p, "Campaign", old, current) {
			if err := recountCampaigns(ctx, db, p, old, current); err != nil {
				return err
			}
		}
	}
	if p.Load {
		return nil // source OpportunityHistory rows load as data
	}
	changed := op == "create"
	for _, name := range opportunityTracked {
		if !reflect.DeepEqual(before[name], data[name]) {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	category, _ := data["ForecastCategoryName"].(string)
	code, err := historyCategory(category)
	if err != nil {
		return err
	}
	// Provisioned principals use D34-31's default owner; OAuth users keep
	// their own ID. A tenant with no active users has no history actor.
	actorID, err := defaultOwner(ctx, db, p)
	if err != nil {
		return err
	}
	var actor any
	if actorID != "" {
		actor = actorID
	}
	historyID, err := recordid.New("008")
	if err != nil {
		return dbError(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO public.opportunity_history
 (tenant_id,id,opportunity_id,stage_name,amount,probability,close_date,forecast_category,created_by_id,last_modified_by_id,created_date,currency_iso_code)
 SELECT tenant_id,$3,id,stage_name,amount,probability,close_date,$4,coalesce($5,last_modified_by_id),coalesce($5,last_modified_by_id),now(),currency_iso_code
 FROM public.opportunities WHERE tenant_id=$1 AND id=$2`, p.Tenant, id, historyID, code, actor)
	return dbError(err)
}

// Check access before locking the parent; locks remain parent before child.
func contactRoleBefore(ctx context.Context, db database, p Principal, op, id string, data map[string]any) error {
	var parent, contact, originalParent, originalContact string
	if op != "create" {
		if err := db.QueryRow(ctx, "SELECT opportunity_id,contact_id FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&parent, &contact); err != nil {
			return dbError(err)
		}
		if err := contactRoleAccess(ctx, db, p, parent, contact, false); err != nil {
			return err
		}
		originalParent, originalContact = parent, contact
	}
	if v, ok := data["OpportunityId"].(string); ok {
		parent = v
	}
	if v, ok := data["ContactId"].(string); ok {
		contact = v
	}
	requested := op == "create" || parent != originalParent
	if err := contactRoleAccess(ctx, db, p, parent, contact, requested); err != nil {
		return err
	}
	parents := []string{parent}
	if op != "create" && originalParent != parent {
		parents = append(parents, originalParent)
		sort.Strings(parents)
	}
	for _, parentID := range parents {
		var locked string
		if err := db.QueryRow(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, parentID).Scan(&locked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) && parentID == parent && requested {
				return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
			}
			return dbError(err)
		}
	}
	if op != "create" {
		// The child may have moved while we waited for its parent. Lock it
		// only after the parents, and fail closed rather than write using
		// authorization and primary-role serialization for the wrong parent.
		// Only a delete needs the lock that also stops new lookups to the row.
		lock := " FOR NO KEY UPDATE"
		if op == "delete" {
			lock = " FOR UPDATE"
		}
		var currentParent, currentContact string
		if err := db.QueryRow(ctx, "SELECT opportunity_id,contact_id FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND id=$2"+lock, p.Tenant, id).Scan(&currentParent, &currentContact); err != nil {
			return dbError(err)
		}
		if currentParent != originalParent || currentContact != originalContact {
			return dbError(pgx.ErrNoRows)
		}
		if err := contactRoleAccess(ctx, db, p, originalParent, originalContact, false); err != nil {
			return err
		}
	}
	// Ownership may also have changed before the parent lock was granted.
	return contactRoleAccess(ctx, db, p, parent, contact, requested)
}

// requested distinguishes an input lookup from an existing role's parent:
// hidden input lookups are invalid references; hidden existing rows are unknown.
func contactRoleAccess(ctx context.Context, db database, p Principal, parent, contact string, requested bool) error {
	o, err := p.Catalog.Object("Opportunity")
	if err != nil {
		return err
	}
	// Object permissions on both parents come first: sharing alone isn't
	// enough (Plan 38 record, "Contact roles").
	oa := p.Perms.Object("Opportunity")
	read, edit, err := recordAccess(ctx, db, p, o, parent, soql.LevelEdit)
	if err != nil {
		return err
	}
	if !read || !oa.Read {
		if requested {
			return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
		}
		return dbError(pgx.ErrNoRows)
	}
	if !edit || !oa.Edit {
		return errInsufficientAccess
	}
	c, err := p.Catalog.Object("Contact")
	if err != nil {
		return err
	}
	read, _, err = recordAccess(ctx, db, p, c, contact, soql.LevelRead)
	if err != nil {
		return err
	}
	if !read || !p.Perms.Object("Contact").Read {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
	}
	return nil
}

func contactRoleAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if data["IsPrimary"] != true {
		return nil
	}
	_, err := db.Exec(ctx, "UPDATE public.opportunity_contact_roles SET is_primary=false,system_modstamp=now() WHERE tenant_id=$1 AND opportunity_id=$2 AND id<>$3 AND is_primary", p.Tenant, data["OpportunityId"], id)
	return dbError(err)
}
