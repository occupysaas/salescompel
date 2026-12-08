package metadata

import (
	"strings"

	"salescompel/internal/fieldtype"
)

// auditFieldNames are the server-set fields every record object carries
// (D30-07), lower-cased.
var auditFieldNames = map[string]bool{"createddate": true, "createdbyid": true, "lastmodifieddate": true, "lastmodifiedbyid": true, "systemmodstamp": true, "isdeleted": true}

// IsAuditField reports whether name is one of the AuditFields.
func IsAuditField(name string) bool { return auditFieldNames[strings.ToLower(name)] }

// AuditFields are CreatedDate, CreatedById, LastModifiedDate,
// LastModifiedById, SystemModstamp and IsDeleted with Salesforce's describe
// flags (D30-07): neither createable nor updateable, not nillable,
// defaulted on create, filterable and sortable.
func AuditFields() []Field {
	stamp := func(name, label, column string) Field {
		f := setupField(name, label, column, fieldtype.DateTime, 0, false, false)
		f.DefaultedOnCreate = true
		return Complete(f)
	}
	user := func(name, label, column, relationship string) Field {
		f := setupLookup(name, label, column, "User", relationship, "", "", false, false, false)
		f.DefaultedOnCreate = true
		return Complete(f)
	}
	return []Field{
		stamp("CreatedDate", "Created Date", "created_date"),
		user("CreatedById", "Created By ID", "created_by_id", "CreatedBy"),
		stamp("LastModifiedDate", "Last Modified Date", "last_modified_date"),
		user("LastModifiedById", "Last Modified By ID", "last_modified_by_id", "LastModifiedBy"),
		stamp("SystemModstamp", "System Modstamp", "system_modstamp"),
		Complete(setupField("IsDeleted", "Deleted", "is_deleted", fieldtype.Checkbox, 0, false, false)),
	}
}

// withAuditFields adds the audit fields fields lacks, in the observed
// describe order: IsDeleted right after Id, the others last. Audit fields an
// object already has (OpportunityHistory, CampaignMember) keep their
// definition and become defaulted on create.
func withAuditFields(fields []Field) []Field {
	has := map[string]bool{}
	out := append([]Field{}, fields...)
	for i, f := range out {
		has[f.Name] = true
		if IsAuditField(f.Name) && !f.Createable {
			out[i].DefaultedOnCreate = true
		}
	}
	for _, f := range AuditFields() {
		if has[f.Name] {
			continue
		}
		if f.Name != "IsDeleted" {
			out = append(out, f)
			continue
		}
		at := 0
		for i, g := range out {
			if g.Name == "Id" {
				at = i + 1
			}
		}
		out = append(out[:at], append([]Field{f}, out[at:]...)...)
	}
	return out
}

// recordObjectFlags sets the describe flags that follow from o being a
// record object (D30-07).
func recordObjectFlags(o *Object) {
	o.Replicateable = Recyclable(*o)
	o.Undeletable = Recyclable(*o) && o.Deletable
}
