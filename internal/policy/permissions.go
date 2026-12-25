package policy

import (
	"encoding/hex"
	"hash/fnv"
	"maps"
	"sort"
	"strings"

	"salescompel/internal/metadata"
)

// ObjectAccess is the CRUD and record-visibility grant on one object.
type ObjectAccess struct{ Read, Create, Edit, Delete, ViewAll, ModifyAll bool }

// FieldAccess is the grant on one permissionable field.
type FieldAccess struct{ Read, Edit bool }

// SystemPerms are the org-wide permissions a permission set can carry.
type SystemPerms struct {
	ModifyAllData, ViewAllData, APIEnabled, ManageUsers, ManagePublicListViews, ConvertLeads                            bool
	RunReports, CreateCustomizeReports, CreateCustomizeDashboards, ManageReportsInPubFolders, ManageDashbdsInPubFolders bool
	EmailSingle                                                                                                         bool
}

// PermissionSet is one profile or permission set. Map keys are canonical API
// names: "Account" and "Account.Phone".
type PermissionSet struct {
	ID      string
	System  SystemPerms
	Objects map[string]ObjectAccess
	Fields  map[string]FieldAccess
}

// Permissions is the additive union of a user's permission sets. The zero
// value denies everything.
type Permissions struct {
	allRecordPermissions bool
	system               SystemPerms
	objects              map[string]ObjectAccess
	fields               map[string]FieldAccess // keys lower-cased
}

// WithFieldRead returns a copy with read access to the named fields on an object.
func (p Permissions) WithFieldRead(object string, names map[string]bool) Permissions {
	fields := maps.Clone(p.fields)
	if fields == nil {
		fields = make(map[string]FieldAccess)
	}
	for name := range names {
		key := strings.ToLower(object + "." + name)
		grant := fields[key]
		grant.Read = true
		fields[key] = grant
	}
	p.fields = fields
	return p
}

// Union merges sets additively: any set granting a permission grants it.
func Union(sets ...PermissionSet) Permissions {
	p := Permissions{objects: map[string]ObjectAccess{}, fields: map[string]FieldAccess{}}
	for _, s := range sets {
		p.system.ModifyAllData = p.system.ModifyAllData || s.System.ModifyAllData
		p.system.ViewAllData = p.system.ViewAllData || s.System.ViewAllData
		p.system.APIEnabled = p.system.APIEnabled || s.System.APIEnabled
		p.system.ManageUsers = p.system.ManageUsers || s.System.ManageUsers
		p.system.ManagePublicListViews = p.system.ManagePublicListViews || s.System.ManagePublicListViews
		p.system.ConvertLeads = p.system.ConvertLeads || s.System.ConvertLeads
		p.system.RunReports = p.system.RunReports || s.System.RunReports
		p.system.CreateCustomizeReports = p.system.CreateCustomizeReports || s.System.CreateCustomizeReports
		p.system.CreateCustomizeDashboards = p.system.CreateCustomizeDashboards || s.System.CreateCustomizeDashboards
		p.system.ManageReportsInPubFolders = p.system.ManageReportsInPubFolders || s.System.ManageReportsInPubFolders
		p.system.ManageDashbdsInPubFolders = p.system.ManageDashbdsInPubFolders || s.System.ManageDashbdsInPubFolders
		p.system.EmailSingle = p.system.EmailSingle || s.System.EmailSingle
		for k, a := range s.Objects {
			o := p.objects[k]
			o.Read, o.Create, o.Edit = o.Read || a.Read, o.Create || a.Create, o.Edit || a.Edit
			o.Delete, o.ViewAll, o.ModifyAll = o.Delete || a.Delete, o.ViewAll || a.ViewAll, o.ModifyAll || a.ModifyAll
			p.objects[k] = o
		}
		for k, a := range s.Fields {
			k = strings.ToLower(k)
			f := p.fields[k]
			f.Read, f.Edit = f.Read || a.Read, f.Edit || a.Edit
			p.fields[k] = f
		}
	}
	return p
}

// WithRecordPermissions grants record CRUD and field access and preserves the caller's sharing permissions.
func (p Permissions) WithRecordPermissions() Permissions {
	p.allRecordPermissions = true
	return p
}

func (p Permissions) System() SystemPerms { return p.system }

// Fingerprint is a stable digest of the grants: two Permissions with the same
// fingerprint grant the same system, object and field access. Cache keys use
// it to notice a profile or permission set change.
func (p Permissions) Fingerprint() string {
	h := fnv.New128a()
	bit := func(on bool) {
		if on {
			_, _ = h.Write([]byte{1})
		} else {
			_, _ = h.Write([]byte{0})
		}
	}
	name := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	bit(p.allRecordPermissions)
	sys := p.system
	for _, on := range []bool{
		sys.ModifyAllData, sys.ViewAllData, sys.APIEnabled, sys.ManageUsers, sys.ManagePublicListViews, sys.ConvertLeads,
		sys.RunReports, sys.CreateCustomizeReports, sys.CreateCustomizeDashboards, sys.ManageReportsInPubFolders,
		sys.ManageDashbdsInPubFolders, sys.EmailSingle,
	} {
		bit(on)
	}
	objects := make([]string, 0, len(p.objects))
	for k := range p.objects {
		objects = append(objects, k)
	}
	sort.Strings(objects)
	for _, k := range objects {
		a := p.objects[k]
		name(k)
		for _, on := range []bool{a.Read, a.Create, a.Edit, a.Delete, a.ViewAll, a.ModifyAll} {
			bit(on)
		}
	}
	fields := make([]string, 0, len(p.fields))
	for k := range p.fields {
		fields = append(fields, k)
	}
	sort.Strings(fields)
	for _, k := range fields {
		a := p.fields[k]
		name(k)
		bit(a.Read)
		bit(a.Edit)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Object returns the effective access, applying Modify All Data and View All
// Data. Line items also need the same access to Opportunity.
func (p Permissions) Object(object string) ObjectAccess {
	if SystemWrittenObject(object) {
		return ObjectAccess{Read: p.Object("Opportunity").Read}
	}
	if metadata.IsFlowView(object) {
		// Read-only views over the flow tables (Plan 66, G4): only Modify All
		// Data or View All Data reads them, and nobody writes them. This runs
		// before the Modify All Data grant below.
		r := p.system.ModifyAllData || p.system.ViewAllData
		return ObjectAccess{Read: r || p.allRecordPermissions, ViewAll: r}
	}
	grantCRUD := p.allRecordPermissions
	p.allRecordPermissions = false
	a := p.objectAccess(object)
	if grantCRUD {
		a.Read, a.Create, a.Edit, a.Delete = true, true, true, true
	}
	return a
}

func (p Permissions) objectAccess(object string) ObjectAccess {
	if p.system.ModifyAllData {
		return ObjectAccess{true, true, true, true, true, true}
	}
	if metadata.IsSetupObject(object) {
		return setupObjectAccess(p.system, object)
	}
	if strings.EqualFold(object, metadata.RecentlyViewedObject) {
		// The running user's own recent items: readable by every API user,
		// never writable. Each row's record is checked again when read.
		return ObjectAccess{Read: p.system.APIEnabled || p.system.ViewAllData}
	}
	if metadata.IsFileObject(object) {
		// Files take no object permissions: every API user may work with
		// them, and record access follows the parent or linked records.
		api := p.system.APIEnabled || p.system.ViewAllData
		return ObjectAccess{Read: api, Create: api, Edit: api, Delete: api, ViewAll: p.system.ViewAllData}
	}
	a := p.objects[object]
	if p.system.ViewAllData {
		a.Read, a.ViewAll = true, true
	}
	if CampaignChild(object) {
		return parentLimitedAccess(a, p.Object("Campaign"))
	}
	if strings.EqualFold(object, "QuoteLineItem") {
		return parentLimitedAccess(a, p.Object("Quote"))
	}
	if strings.EqualFold(object, "OpportunityLineItem") || strings.EqualFold(object, "Quote") {
		return parentLimitedAccess(a, p.Object("Opportunity"))
	}
	return a
}

// parentLimitedAccess limits child CRUD to the controlling parent's permissions.
func parentLimitedAccess(a, parent ObjectAccess) ObjectAccess {
	if !parent.Read {
		return ObjectAccess{}
	}
	if !parent.Edit {
		a.Create, a.Edit, a.Delete, a.ModifyAll = false, false, false, false
	}
	return a
}

// setupObjectAccess is the read rule for setup objects, which never take
// ObjectPermissions grants: every API-enabled user reads User and
// Organization, OpportunityStage, LeadStatus, CurrencyType and EmailTemplate
// (its sharing clause limits the rows, Plan 79 D79-08); the others need Manage Users or View All Data. Empty
// permissions (an inactive or unknown user) read nothing. Writes follow the
// setup write rules in internal/records.
func setupObjectAccess(s SystemPerms, object string) ObjectAccess {
	everyone := strings.EqualFold(object, "User") || strings.EqualFold(object, "Organization") || strings.EqualFold(object, "OpportunityStage") || strings.EqualFold(object, "RecordType") || strings.EqualFold(object, "LeadStatus") || strings.EqualFold(object, "EmailTemplate") || strings.EqualFold(object, metadata.CurrencyTypeObject) || metadata.IsSharingSetupObject(object) || metadata.IsTerritoryObject(object)
	if metadata.IsShareObject(object) {
		// Every API user reads and writes share rows; the share rules
		// (internal/records) decide which rows and writes (D34-04).
		api := s.APIEnabled || s.ManageUsers || s.ViewAllData
		return ObjectAccess{Read: api, Create: api, Edit: api, Delete: api}
	}
	if metadata.IsForecastObject(object) {
		// Every API user reads the forecast objects; the access predicate
		// limits the rows to the user's part of the role hierarchy. Managers
		// write adjustments; the write rules decide which (D81-07, D81-08).
		api := s.APIEnabled || s.ManageUsers || s.ViewAllData
		write := api && metadata.IsForecastAdjustment(object)
		return ObjectAccess{Read: api, Create: write, Edit: write, Delete: write, ViewAll: s.ViewAllData}
	}
	if metadata.IsApprovalObject(object) {
		// Every API user reads the approval objects; the access predicate
		// limits requests to records the user can read. An admin or the
		// current approver reassigns a work item; the write rules decide
		// (D75-12, D75-13).
		api := s.APIEnabled || s.ManageUsers || s.ViewAllData
		return ObjectAccess{Read: api, Edit: api && metadata.IsApprovalWorkitem(object), ViewAll: s.ViewAllData}
	}
	read := (everyone && s.APIEnabled) || s.ManageUsers || s.ViewAllData
	return ObjectAccess{Read: read, ViewAll: s.ViewAllData}
}

// FieldRead reports whether the field can be read on the object.
func (p Permissions) FieldRead(object string, f metadata.Field) bool {
	if SystemWrittenObject(object) {
		switch f.Name {
		case "ForecastCategory":
			f.Name = "ForecastCategoryName"
			return p.FieldRead("Opportunity", f)
		case "StageName", "Amount", "Probability", "CloseDate":
			return p.FieldRead("Opportunity", f)
		}
	}
	o := p.Object(object)
	if !o.Read {
		return false
	}
	// Setup-object, file, RecentlyViewed and flow view fields have no
	// field-level security.
	if p.allRecordPermissions || !Permissionable(f) || p.system.ModifyAllData || p.system.ViewAllData || metadata.IsSetupObject(object) || metadata.IsFileObject(object) ||
		strings.EqualFold(object, metadata.RecentlyViewedObject) || metadata.IsFlowView(object) {
		return true
	}
	return p.fields[fieldKey(object, f)].Read
}

// FieldEdit reports whether the field can be written on the object.
func (p Permissions) FieldEdit(object string, f metadata.Field) bool {
	o := p.Object(object)
	if !(o.Create || o.Edit) || !(f.Createable || f.Updateable) {
		return false
	}
	if p.allRecordPermissions || !Permissionable(f) || p.system.ModifyAllData || metadata.IsFileObject(object) {
		return true
	}
	return p.fields[fieldKey(object, f)].Edit
}

func fieldKey(object string, f metadata.Field) string {
	return strings.ToLower(object + "." + f.Name)
}

// Permissionable reports whether field-level security can be set on f. It is
// false for Id, required (non-nillable), name, generated and system fields.
func Permissionable(f metadata.Field) bool { return metadata.Permissionable(f) }

// CampaignChild identifies objects whose writes require campaign edit access.
func CampaignChild(object string) bool {
	return strings.EqualFold(object, "CampaignMember") || strings.EqualFold(object, "CampaignMemberStatus")
}

// SystemWrittenObject identifies snapshots that never accept client writes.
func SystemWrittenObject(object string) bool { return strings.EqualFold(object, "OpportunityHistory") }

// ReadParent is the record object controlling a share row's read access.
// Other controlled children use ControllingField.
func ReadParent(object string) (string, bool) {
	return metadata.ShareParent(object)
}
