package soql

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Level is the record access a statement needs (Plan 34 spec, Enforcement).
type Level int

const (
	LevelRead Level = iota
	LevelEdit
	LevelDelete
	LevelOwner // Manual shares and transfers require ownership even with territory All.
)

// SharingClause returns a SQL boolean admitting the rows of alias (a row of
// obj) that p may reach at level, or "" when every row is admitted. The
// clause reads ownership, the closure tables, manual shares and owner rules
// in the caller's transaction (spec "The access predicate"). addArg appends
// a parameter and returns its number, continuing the caller's numbering.
// spec: shr-10, shr-11
func SharingClause(p *policy.Principal, alias string, obj metadata.Object, level Level, addArg func(any) int) string {
	if p == nil {
		return "FALSE"
	}
	s := &sharer{p: p, addArg: addArg}
	if level == LevelOwner {
		// Keep the delete path's parent and ownership rules, excluding
		// territory grants at every step, including a controlling parent.
		s.ownerOnly = true
		level = LevelDelete
	}
	return s.clause(alias, obj, level, 0)
}

type sharer struct {
	ownerOnly bool
	p         *policy.Principal
	addArg    func(any) int
	user      string
	tenant    string
}

func (s *sharer) userParam() string {
	if s.user == "" {
		s.user = "$" + itoa(s.addArg(s.p.User))
	}
	return s.user
}

// principals is uncorrelated (tenant and user are parameters), so the
// database evaluates it once per statement as a hashed subplan.
func (s *sharer) principals(string) string {
	if s.tenant == "" {
		s.tenant = "$" + itoa(s.addArg(s.p.Tenant))
	}
	return "(SELECT up.principal_id FROM sc_sharing.user_principals up WHERE up.tenant_id=" + s.tenant + " AND up.user_id=" + s.userParam() + ")"
}

func levels(level Level) string {
	if level == LevelRead {
		return "('Read','Edit')"
	}
	return "('Edit')"
}

func (s *sharer) object(name string) (metadata.Object, bool) {
	if s.p.Catalog == nil {
		return metadata.Object{}, false
	}
	o, err := s.p.Catalog.Object(name)
	return o, err == nil
}

func column(o metadata.Object, field string) string {
	for _, f := range o.Fields {
		if f.Name == field {
			return pgx.Identifier{f.Column}.Sanitize()
		}
	}
	return ""
}

func (s *sharer) clause(alias string, obj metadata.Object, level Level, depth int) string {
	if depth > 4 {
		return "FALSE"
	}
	if metadata.IsForecastObject(obj.Name) {
		return s.forecastObject(alias, obj)
	}
	if metadata.IsApprovalObject(obj.Name) {
		return s.approvalClause(alias, obj, level, depth)
	}
	activity := metadata.IsActivityObject(obj.Name) || obj.Name == "Note"
	if activity || metadata.IsFileObject(obj.Name) || metadata.IsEmailObject(obj.Name) {
		if s.p.Perms.Bypass(obj.Name, level != LevelRead) {
			return ""
		}
		switch {
		case activity:
			return s.activityClause(alias, obj, level, depth)
		case metadata.IsEmailObject(obj.Name):
			return s.emailClause(alias, obj, level, depth)
		}
		return s.fileClause(alias, obj, level, depth)
	}
	if policy.CampaignChild(obj.Name) {
		parent := func(name, col string, l Level) string {
			o, ok := s.object(name)
			if !ok || !s.p.Perms.Object(name).Read {
				return "FALSE"
			}
			predicate := s.parent(alias, col, o, l, depth)
			if predicate == "" {
				return alias + "." + col + " IS NOT NULL"
			}
			return predicate
		}
		if level == LevelDelete {
			level = LevelEdit
		}
		campaign := parent("Campaign", "campaign_id", level)
		if obj.Name == "CampaignMemberStatus" {
			return campaign
		}
		return "(" + campaign + " AND CASE WHEN " + alias + ".contact_id IS NOT NULL THEN " + parent("Contact", "contact_id", LevelRead) + " ELSE " + parent("Lead", "lead_id", LevelRead) + " END)"
	}
	if parent, ok := policy.ReadParent(obj.Name); ok {
		// Share rows inherit their parent record access.
		po, ok := s.object(parent)
		col := column(obj, parent+"Id")
		if !ok || col == "" {
			return "FALSE"
		}
		return s.parent(alias, col, po, LevelRead, depth)
	}
	switch strings.ToLower(obj.Name) {
	case "quote", "quotelineitem":
		if level == LevelDelete {
			level = LevelEdit
		}
		fallthrough
	case "opportunitycontactrole", "opportunityhistory", "opportunitylineitem":
		f, ok := policy.ControllingField(obj)
		po, found := s.object(firstOf(f.ReferenceTo))
		if !ok || !found {
			return "FALSE"
		}
		return s.parent(alias, pgx.Identifier{f.Column}.Sanitize(), po, level, depth)
	}
	if metadata.IsTerritoryObject(obj.Name) {
		return s.territoryObject(alias, obj, depth)
	}
	if obj.Name == "Group" {
		return s.territoryGroup(alias)
	}
	if obj.Name == "EmailTemplate" {
		return s.emailTemplateClause(alias, obj, level) // Plan 79, D79-08
	}
	if metadata.IsSetupObject(obj.Name) || column(obj, "OwnerId") == "" {
		return "" // setup objects keep Plan 33's rules; they have no owner
	}
	if s.p.Perms.Bypass(obj.Name, level != LevelRead) {
		return "" // shr-09
	}
	switch owd := s.p.Sharing.Access(obj); owd {
	case metadata.AccessControlledByParent:
		f, ok := policy.ControllingField(obj)
		po, found := s.object(firstOf(f.ReferenceTo))
		if !ok || !found {
			return "FALSE"
		}
		col := alias + "." + pgx.Identifier{f.Column}.Sanitize()
		parent := s.parent(alias, pgx.Identifier{f.Column}.Sanitize(), po, level, depth)
		if parent == "" {
			parent = col + " IS NOT NULL"
		}
		// A contact with no Account is private to its owner (D34-23).
		return "(" + parent + " OR (" + col + " IS NULL AND " + alias + ".owner_id=" + s.userParam() + "))"
	case metadata.AccessEdit:
		if level != LevelDelete {
			return ""
		}
	case metadata.AccessRead:
		if level == LevelRead {
			return ""
		}
	case metadata.AccessNone:
	default:
		return "FALSE" // shr-12: an OWD the candidate can't evaluate grants nothing
	}
	terms := s.terms(alias, obj, level)
	if strings.EqualFold(obj.Name, "Account") && level == LevelRead {
		terms = append(terms, s.implicitParent(alias))
	}
	if strings.EqualFold(obj.Name, "Account") {
		terms = append(terms, s.territory(alias, "id", "account_access_level", level)...)
	}
	if strings.EqualFold(obj.Name, "Contact") {
		terms = append(terms, s.accountChild(alias, obj, "contact_access_for_account_owner", "contact_access_level", "contact_access_level", level)...)
		terms = append(terms, s.territory(alias, column(obj, "AccountId"), "contact_access_level", level)...)
	}
	if strings.EqualFold(obj.Name, "Opportunity") {
		terms = append(terms, s.accountChild(alias, obj, "opportunity_access_for_account_owner", "opportunity_access_level", "opportunity_access_level", level)...)
		terms = append(terms, s.territory(alias, column(obj, "AccountId"), "opportunity_access_level", level)...)
	}
	return "(" + strings.Join(terms, " OR ") + ")"
}

// terms are ownership (with the hierarchy), manual shares and owner rules.
// Delete needs owner-level access: ownership or the hierarchy only.
func (s *sharer) terms(alias string, obj metadata.Object, level Level) []string {
	out := []string{alias + ".owner_id IN " + s.principals(alias)}
	if level == LevelDelete {
		return out
	}
	out = append(out,
		"EXISTS(SELECT 1 FROM sc_sharing.shares sh WHERE sh.tenant_id="+alias+".tenant_id AND sh.record_id="+alias+".id AND sh.access_level IN "+levels(level)+" AND sh.user_or_group_id IN "+s.principals(alias)+")",
		"EXISTS(SELECT 1 FROM sc_sharing.owner_rules ru JOIN sc_sharing.user_groups src ON src.tenant_id=ru.tenant_id AND src.group_id=ru.source_group_id AND src.user_id="+alias+".owner_id"+
			" WHERE ru.tenant_id="+alias+".tenant_id AND ru.object_id=$"+itoa(s.addArg(obj.ID))+" AND ru.access_level IN "+levels(level)+" AND ru.target_group_id IN "+s.principals(alias)+")")
	return out
}

// territory gives access through the territories of the active model
// (Plan 82, D82-04): the account in column col of alias is assigned to a
// territory the caller is in, or to one below it, and the territory's level
// for the object covers level. Only an account level of All covers Delete.
// The caller's principals hold those territory IDs; without an active model
// there is no term.
func (s *sharer) territory(alias, col, levelColumn string, level Level) []string {
	if s.ownerOnly || !s.p.Sharing.Territories() || col == "" {
		return nil
	}
	in := levels(level)
	switch {
	case levelColumn != "account_access_level" && level == LevelDelete:
		return nil
	case levelColumn == "account_access_level" && level == LevelDelete:
		in = "('All')"
	case levelColumn == "account_access_level" && level == LevelEdit:
		in = "('Edit','All')"
	case levelColumn == "account_access_level":
		in = "('Read','Edit','All')"
	}
	return []string{"EXISTS(SELECT 1 FROM sc_setup.object_territory2_associations ta JOIN sc_setup.territory2 tt ON tt.tenant_id=ta.tenant_id AND tt.id=ta.territory2_id" +
		" WHERE ta.tenant_id=" + alias + ".tenant_id AND ta.object_id=" + alias + "." + col + " AND tt." + levelColumn + " IN " + in + " AND ta.territory2_id IN " + s.principals(alias) + ")"}
}

// territoryObject limits what a user without Manage Users or View All Data
// reads of the territory objects (Plan 82, D82-11): only the active model
// and what belongs to it, and an account assignment only when they can read
// the account. Territory types belong to no model and are always readable.
func (s *sharer) territoryObject(alias string, obj metadata.Object, depth int) string {
	if sys := s.p.Perms.System(); sys.ManageUsers || sys.ViewAllData || sys.ModifyAllData {
		return ""
	}
	const active = "EXISTS(SELECT 1 FROM sc_setup.territory2_models am WHERE am.tenant_id=%s.tenant_id AND am.id=%s AND am.state='Active')"
	model := func(id string) string { return strings.ReplaceAll(strings.Replace(active, "%s", alias, 1), "%s", id) }
	territory := func(col string) string {
		return "EXISTS(SELECT 1 FROM sc_setup.territory2 at JOIN sc_setup.territory2_models am ON am.tenant_id=at.tenant_id AND am.id=at.territory2_model_id AND am.state='Active'" +
			" WHERE at.tenant_id=" + alias + ".tenant_id AND at.id=" + alias + "." + col + ")"
	}
	rule := "EXISTS(SELECT 1 FROM sc_setup.object_territory2_assignment_rules ar JOIN sc_setup.territory2_models am ON am.tenant_id=ar.tenant_id AND am.id=ar.territory2_model_id AND am.state='Active'" +
		" WHERE ar.tenant_id=" + alias + ".tenant_id AND ar.id=" + alias + ".rule_id)"
	switch strings.ToLower(obj.Name) {
	case "territory2type":
		return ""
	case "territory2model":
		return alias + ".state='Active'"
	case "territory2", "objectterritory2assignmentrule":
		return model(alias + ".territory2_model_id")
	case "userterritory2association":
		return territory("territory2_id")
	case "objectterritory2assignmentruleitem":
		return rule
	case "ruleterritory2association":
		return "(" + rule + " AND " + territory("territory2_id") + ")"
	case "objectterritory2association":
		account, ok := s.object("Account")
		if !ok || !s.p.Perms.Object("Account").Read {
			return "FALSE"
		}
		out := territory("territory2_id")
		if readable := s.parent(alias, "object_id", account, LevelRead, depth); readable != "" {
			out = "(" + out + " AND " + readable + ")"
		}
		return out
	}
	return "FALSE"
}

// ForecastReadable reports whether the principal may see sums of opportunity
// amounts: Read on Opportunity and on Opportunity.Amount (Plan 81, D81-07).
func ForecastReadable(p policy.Principal) bool {
	if p.Catalog == nil || !p.Perms.Object("Opportunity").Read {
		return false
	}
	o, err := p.Catalog.Object("Opportunity")
	if err != nil {
		return false
	}
	for _, f := range o.Fields {
		if f.Name == "Amount" {
			return p.Perms.FieldRead("Opportunity", f)
		}
	}
	return false
}

// forecastObject limits the forecast objects to the user's part of the role
// hierarchy (Plan 81, D81-07): items and quotas of the user and of everyone
// in a role below, and the adjustments made by them or those below. View All Data and
// Modify All Data read everything. Periods and forecast types are not
// limited. Without Read on Opportunity none of the numbers is readable.
func (s *sharer) forecastObject(alias string, obj metadata.Object) string {
	item := strings.EqualFold(obj.Name, "ForecastingItem")
	if sys := s.p.Perms.System(); sys.ViewAllData || sys.ModifyAllData {
		if item {
			return alias + ".reader_id IS NULL"
		}
		return ""
	}
	mine := func(col string) string { return alias + "." + col + " IN " + s.principals(alias) }
	switch strings.ToLower(obj.Name) {
	case "period", "forecastingtype":
		return ""
	}
	// The numbers are sums of opportunity amounts: without Read on
	// Opportunity and on its Amount field a user reads none of them.
	if !ForecastReadable(*s.p) {
		return "FALSE"
	}
	if strings.EqualFold(obj.Name, "ForecastingQuota") && s.p.Perms.System().ManageUsers {
		return "" // who sets quotas reads them
	}
	switch strings.ToLower(obj.Name) {
	case "forecastingitem":
		return alias + ".reader_id=" + s.userParam()
	case "forecastingquota":
		return mine("quota_owner_id")
	case "forecastingadjustment":
		return mine("owner_id")
	}
	return "FALSE"
}

// territoryGroup hides the groups of territories outside the active model
// from the users territoryObject limits, so a group's name doesn't show a
// territory that Territory2 hides (D82-11). Other groups are unaffected.
func (s *sharer) territoryGroup(alias string) string {
	if sys := s.p.Perms.System(); sys.ManageUsers || sys.ViewAllData || sys.ModifyAllData {
		return ""
	}
	return "(" + alias + ".territory2_id IS NULL OR EXISTS(SELECT 1 FROM sc_setup.territory2 at JOIN sc_setup.territory2_models am ON am.tenant_id=at.tenant_id AND am.id=at.territory2_model_id AND am.state='Active'" +
		" WHERE at.tenant_id=" + alias + ".tenant_id AND at.id=" + alias + ".territory2_id))"
}

// parent admits alias when its parent row (column col of alias) is
// admitted at level.
func (s *sharer) parent(alias, col string, po metadata.Object, level Level, depth int) string {
	pa := "sp" + itoa(depth+1)
	c := s.clause(pa, po, level, depth+1)
	if c == "" {
		return ""
	}
	return "EXISTS(SELECT 1 FROM " + po.TableSQL() + " " + pa + " WHERE " + pa + ".tenant_id=" + alias + ".tenant_id AND " + pa + ".id=" + alias + "." + col + " AND " + c + ")"
}

// implicitParent gives Read on an Account through ownership, the hierarchy,
// shares or rules on its Contacts or Opportunities. View All does not count;
// ControlledByParent children imply nothing (D34-21).
func (s *sharer) implicitParent(alias string) string {
	var out []string
	for _, name := range []string{"Contact", "Opportunity"} {
		// Opportunity can imply an Account read only when the caller can
		// read the child object. Keep Contact's Plan 34 terms unchanged.
		if name == "Opportunity" && !s.p.Perms.Object(name).Read {
			continue
		}
		child, ok := s.object(name)
		col := column(child, "AccountId")
		if !ok || col == "" {
			continue
		}
		switch s.p.Sharing.Access(child) {
		case metadata.AccessNone, metadata.AccessRead, metadata.AccessEdit:
		default:
			continue // a child that fails closed cannot imply Account Read
		}
		out = append(out, "EXISTS(SELECT 1 FROM "+child.TableSQL()+" ic WHERE ic.tenant_id="+alias+".tenant_id AND ic."+col+"="+alias+".id AND ("+strings.Join(s.terms("ic", child, LevelRead), " OR ")+"))")
	}
	if len(out) == 0 {
		return "FALSE"
	}
	return "(" + strings.Join(out, " OR ") + ")"
}

// accountChild gives a private child access through the parent
// Account's owner (and their managers) at the owner's role setting, to
// grantees of an AccountShare whose child access covers level, and to
// target groups of an Account owner rule whose child access covers level
// (D34-22, D34-06, D34-30).
func (s *sharer) accountChild(alias string, child metadata.Object, roleColumn, shareColumn, ruleColumn string, level Level) []string {
	account, ok := s.object("Account")
	col := column(child, "AccountId")
	if !ok || col == "" || level == LevelDelete {
		return nil
	}
	// A role set to None gives nothing; no role or no setting reads.
	roleLevel := " AND coalesce(ro." + roleColumn + ",'Read')<>'None'"
	if level == LevelEdit {
		roleLevel = " AND ro." + roleColumn + "='Edit'"
	}
	return []string{
		"EXISTS(SELECT 1 FROM " + account.TableSQL() + " ia JOIN sc_setup.users ow ON ow.tenant_id=ia.tenant_id AND ow.id=ia.owner_id" +
			" LEFT JOIN sc_setup.user_roles ro ON ro.tenant_id=ow.tenant_id AND ro.id=ow.user_role_id" +
			" WHERE ia.tenant_id=" + alias + ".tenant_id AND ia.id=" + alias + "." + col + " AND ia.owner_id IN " + s.principals(alias) + roleLevel + ")",
		"EXISTS(SELECT 1 FROM sc_sharing.shares cs WHERE cs.tenant_id=" + alias + ".tenant_id AND cs.record_id=" + alias + "." + col +
			" AND cs." + shareColumn + " IN " + levels(level) + " AND cs.user_or_group_id IN " + s.principals(alias) + ")",
		"EXISTS(SELECT 1 FROM " + account.TableSQL() + " ra JOIN sc_sharing.user_groups rsrc ON rsrc.tenant_id=ra.tenant_id AND rsrc.user_id=ra.owner_id" +
			" JOIN sc_sharing.owner_rules cr ON cr.tenant_id=ra.tenant_id AND cr.source_group_id=rsrc.group_id" +
			" WHERE ra.tenant_id=" + alias + ".tenant_id AND ra.id=" + alias + "." + col + " AND cr.object_id=$" + itoa(s.addArg(account.ID)) +
			" AND cr." + ruleColumn + " IN " + levels(level) + " AND cr.target_group_id IN " + s.principals(alias) + ")",
	}
}

func firstOf(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// shareAnd is " AND <predicate>" for alias's rows of obj at Read, or "".
func (c *compiler) shareAnd(alias string, obj metadata.Object) string {
	if c.access == nil {
		if strings.EqualFold(obj.Name, "ForecastingItem") {
			return " AND " + alias + ".reader_id IS NULL"
		}
		return ""
	}
	if s := SharingClause(c.access, alias, obj, LevelRead, c.addArg); s != "" {
		return " AND " + s
	}
	return ""
}
