package metadata

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// SalesforcePrefixes pins each seeded standard object to the key prefix
// Salesforce gives it, so migrated record IDs keep their meaning. It is keyed
// by object, not by prefix: Salesforce shares some prefixes between objects.
var SalesforcePrefixes = map[string]string{
	"Account": "001", "Contact": "003", "Lead": "00Q", "Opportunity": "006",
	"OpportunityLineItem": "00k", "OpportunityContactRole": "00K", "OpportunityHistory": "008",
	"Campaign": "701", "CampaignMember": "00v", "CampaignMemberStatus": "01Y",
	"Product2": "01t", "Pricebook2": "01s", "PricebookEntry": "01u",
	"Task": "00T", "Event": "00U", "Note": "002", "EmailMessage": "02s", "EmailMessageRelation": "0CZ",
	"Quote": "0Q0", "QuoteLineItem": "0QL",
	"Organization": "00D", "User": "005", "Profile": "00e", "UserRole": "00E", "Group": "00G",
	// Plan 81, assumed (G81-02): no org was available to read the prefixes from.
	"Period": "026", "ForecastingType": "0Db", "ForecastingQuota": "0J9", "ForecastingAdjustment": "0Ja", "ForecastingItem": "0Dc",
	"GroupMember": "011", "PermissionSet": "0PS", "PermissionSetAssignment": "0Pa",
	"ObjectPermissions": "110", "FieldPermissions": "01k",
	"AccountShare": "00r", "OpportunityShare": "00t", "ContactShare": "03s",
	"ProcessDefinition": "04a", "ProcessInstance": "04g", "ProcessInstanceStep": "04h", "ProcessInstanceWorkitem": "04i", "ProcessInstanceHistory": "",
	"OpportunityStage": "01J", "LeadStatus": "01g" /* seeded 01g; Salesforce 01J, kept by ruling (existing tenant IDs), see gaps */, "RecordType": "012", "EmailTemplate": "00X",
	"Attachment": "00P", "ContentDocument": "069", "ContentVersion": "068", "ContentDocumentLink": "06A",
	"AssignmentRule": "01Q", // assumed (Plan 76, D76-18): only a rule ID in Plan 32's observed Bulk error
	// Plan 82, assumed (G82-02): no org was available to read the prefixes from.
	"Territory2Model": "0MA", "Territory2Type": "0M5", "Territory2": "0MI",
	"UserTerritory2Association": "0R0", "ObjectTerritory2Association": "0R1",
	"ObjectTerritory2AssignmentRule": "0OH", "ObjectTerritory2AssignmentRuleItem": "0OL", "RuleTerritory2Association": "0OK",
}

func validPrefixShape(p string) bool {
	if len(p) != 3 {
		return false
	}
	for _, c := range p {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

// AdoptPrefix gives an empty custom object the source org's key prefix. It
// returns (true, "", nil) when the prefix changed, or (false, reason, nil)
// with reason object-not-custom, object-has-records, prefix-taken or
// prefix-invalid. The caller holds pg_advisory_xact_lock(CatalogLock) and
// must bump the catalog revision (BumpRevisionTx) after a change.
func AdoptPrefix(ctx context.Context, tx pgx.Tx, tenant, object, prefix string) (bool, string, error) {
	var id, schema, table, current string
	var standard bool
	e := tx.QueryRow(ctx, `SELECT id,standard,physical_schema,physical_table,prefix FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name=$2`, tenant, object).Scan(&id, &standard, &schema, &table, &current)
	if e == pgx.ErrNoRows {
		return false, "object-not-custom", nil
	}
	if e != nil {
		return false, "", e
	}
	if standard || schema != "sc_records" {
		return false, "object-not-custom", nil
	}
	if !validPrefixShape(prefix) {
		return false, "prefix-invalid", nil
	}
	for _, p := range SalesforcePrefixes {
		if p == prefix {
			return false, "prefix-invalid", nil
		}
	}
	if prefix == current {
		return true, "", nil
	}
	var taken bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_catalog.objects WHERE tenant_id=$1 AND prefix=$2 AND id<>$3)`, tenant, prefix, id).Scan(&taken); e != nil {
		return false, "", e
	}
	if taken {
		return false, "prefix-taken", nil
	}
	var has bool
	live, bin := pgx.Identifier{schema, table}.Sanitize(), pgx.Identifier{BinSchema, table}.Sanitize()
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM `+live+` WHERE tenant_id=$1) OR EXISTS(SELECT FROM `+bin+` WHERE tenant_id=$1)`, tenant).Scan(&has); e != nil {
		return false, "", e
	}
	if has {
		return false, "object-has-records", nil
	}
	if _, e = tx.Exec(ctx, `UPDATE sc_catalog.objects SET prefix=$3 WHERE tenant_id=$1 AND id=$2`, tenant, id, prefix); e != nil {
		return false, "", e
	}
	return true, "", nil
}
