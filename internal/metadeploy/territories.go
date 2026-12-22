package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// Plan 82 (D82-12): the four territory metadata types. Validation checks a
// file's shape and what it refers to; the files are stored byte for byte for
// retrieve, and applyTerritories writes all of a deploy's territory
// components to the territory tables in dependency order, whatever order the
// deploy lists them in. A deploy never changes a model's state.
var territoryTypes = []string{"Territory2Type", "Territory2Model", "Territory2", "Territory2Rule"}

var (
	territoryName      = regexp.MustCompile(`^[A-Za-z](_?[A-Za-z0-9])*$`)
	accountLevels      = map[string]bool{"Read": true, "Edit": true, "All": true}
	childLevels        = map[string]bool{"None": true, "Read": true, "Edit": true}
	territoryLevelTags = [][2]string{{"accountAccessLevel", "account_access_level"}, {"opportunityAccessLevel", "opportunity_access_level"}, {"caseAccessLevel", "case_access_level"}, {"contactAccessLevel", "contact_access_level"}}
)

// territoryLabel is the component's label: <name>, or <label> as the
// documented rule sample writes it.
func territoryLabel(n *mdapi.Node) string {
	if v := strings.TrimSpace(n.Value("name")); v != "" {
		return v
	}
	return strings.TrimSpace(n.Value("label"))
}

// territoryRuleItems reads a rule's items in file order.
func territoryRuleItems(n *mdapi.Node) []assignment.Criterion {
	var out []assignment.Criterion
	for _, item := range named(n, "ruleItems") {
		out = append(out, assignment.Criterion{Field: strings.TrimSpace(item.Value("field")), Operation: strings.TrimSpace(item.Value("operation")), Value: item.Value("value")})
	}
	return out
}

// territoryInactiveText starts the warning for a rule declared active that
// is stored inactive.
const territoryInactiveText = "The rule was stored inactive: "

// TerritoryRuleInactive reports that warning among a rule's messages.
func TerritoryRuleInactive(ms []mdapi.DeployMessage) bool {
	for _, m := range ms {
		if m.ProblemType == "Warning" && strings.HasPrefix(m.Problem, territoryInactiveText) {
			return true
		}
	}
	return false
}

func truthy(s string) bool {
	return strings.EqualFold(strings.TrimSpace(s), "true") || strings.TrimSpace(s) == "1"
}

// hasFile reports whether the deploy carries path, in any case.
func (s *Snapshot) hasFile(path string) bool {
	for name := range s.Files {
		if strings.EqualFold(name, path) {
			return true
		}
	}
	return false
}

func (s *Snapshot) territoryExists(ctx context.Context, query string, args ...any) (bool, error) {
	var found bool
	err := s.Tx.QueryRow(ctx, "select exists("+query+")", append([]any{s.Tenant}, args...)...).Scan(&found)
	return found, err
}

const territoryInModel = ` from sc_setup.%s x join sc_setup.territory2_models m on m.tenant_id=x.tenant_id and m.id=x.territory2_model_id
 where x.tenant_id=$1 and lower(m.developer_name)=lower($2) and lower(x.developer_name)=lower($3)`

func territoryComponent(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	n := c.Node
	if n == nil || n.Name != c.Type {
		return failure(c, "Expected a "+c.Type+" document")
	}
	model, name, nested := strings.Cut(c.FullName, ".")
	if !nested {
		name = model
	}
	if !territoryName.MatchString(name) || !territoryName.MatchString(model) {
		return failure(c, "The name can only contain underscores and alphanumeric characters. It must begin with a letter, not end with an underscore and not contain two consecutive underscores.")
	}
	if territoryLabel(n) == "" {
		return failure(c, "Required field is missing: name")
	}
	var ms []mdapi.DeployMessage
	if nested || c.Type == "Territory2Model" {
		var state string
		err := s.Tx.QueryRow(ctx, "select state from sc_setup.territory2_models where tenant_id=$1 and lower(developer_name)=lower($2)", s.Tenant, model).Scan(&state)
		switch {
		case errors.Is(err, pgx.ErrNoRows) && nested && !s.hasFile("territory2Models/"+model+"/"+model+".territory2Model"):
			return failure(c, "In field: territory2Model - no Territory2Model named "+model+" found")
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return failure(c, err.Error())
		case state == metadata.TerritoryArchived:
			return failure(c, "The territory model "+model+" is archived and can't be changed.")
		}
	}
	switch c.Type {
	case "Territory2Type":
		if v := strings.TrimSpace(n.Value("priority")); v != "" {
			if _, err := strconv.Atoi(v); err != nil {
				return failure(c, "priority must be a whole number")
			}
		}
	case "Territory2":
		for i, tag := range territoryLevelTags {
			v := strings.TrimSpace(n.Value(tag[0]))
			if v != "" && (i == 0 && !accountLevels[v] || i > 0 && !childLevels[v]) {
				return failure(c, "Invalid value for "+tag[0]+": "+v)
			}
		}
		kind := strings.TrimSpace(n.Value("territory2Type"))
		if kind == "" {
			return failure(c, "Required field is missing: territory2Type")
		}
		if found, err := s.territoryExists(ctx, "select from sc_setup.territory2_types where tenant_id=$1 and lower(developer_name)=lower($2)", kind); err != nil {
			return failure(c, err.Error())
		} else if !found && !s.hasFile("territory2Types/"+kind+".territory2Type") {
			return failure(c, "In field: territory2Type - no Territory2Type named "+kind+" found")
		}
		if parent := strings.TrimSpace(n.Value("parentTerritory")); parent != "" {
			if strings.EqualFold(parent, name) {
				return failure(c, "A territory can't be its own parent.")
			}
			if found, err := s.territoryExists(ctx, "select"+fmt.Sprintf(territoryInModel, "territory2"), model, parent); err != nil {
				return failure(c, err.Error())
			} else if !found && !s.hasFile("territory2Models/"+model+"/territories/"+parent+".territory2") {
				return failure(c, "In field: parentTerritory - no Territory2 named "+parent+" found in "+model)
			}
		}
		for _, a := range named(n, "ruleAssociations") {
			rule := strings.TrimSpace(a.Value("ruleName"))
			if found, err := s.territoryExists(ctx, "select"+fmt.Sprintf(territoryInModel, "object_territory2_assignment_rules"), model, rule); err != nil {
				return failure(c, err.Error())
			} else if !found && !s.hasFile("territory2Models/"+model+"/rules/"+rule+".territory2Rule") {
				return failure(c, "In field: ruleName - no Territory2Rule named "+rule+" found in "+model)
			}
		}
		for _, tag := range []string{"customFields", "objectAccessLevels"} {
			if n.Child(tag) != nil {
				ms = append(ms, warning(c, "SalesCompel keeps "+tag+" in the stored file and does not apply it."))
			}
		}
	case "Territory2Rule":
		if v := strings.TrimSpace(n.Value("objectType")); v != "" && v != "Account" {
			return failure(c, "Territory assignment rules are supported for accounts only.")
		}
		items := territoryRuleItems(n)
		if len(items) > 10 {
			return failure(c, "A territory assignment rule can have up to 10 rule items.")
		}
		if truthy(n.Value("active")) {
			if err := records.CheckTerritoryRule(&s.Snapshot, name, n.Value("booleanFilter"), items); err != nil {
				ms = append(ms, warning(c, territoryInactiveText+err.Error()+"."))
			}
		}
	}
	raw := s.Files[c.FileName]
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		return storeBytes(ctx, tx, s.Tenant, s.User, c, raw)
	}}
}

// applyTerritories writes the deploy's territory components to the tables:
// types, then models, then territories and their parents, then rules with
// their items, then each territory's rule associations. New models start in
// Planning. It ends with the sharing closure, which the hierarchy feeds.
func applyTerritories(ctx context.Context, tx pgx.Tx, tenant string, ops []operation) error {
	by := map[string][]mdapi.Component{}
	for _, op := range ops {
		if !op.deletion && appliers[op.c.Type] != nil && op.c.Node != nil && contains(territoryTypes, op.c.Type) {
			by[op.c.Type] = append(by[op.c.Type], op.c)
		}
	}
	if len(by) == 0 {
		return nil
	}
	newID := func(object string) (string, error) { return recordid.New(metadata.SalesforcePrefixes[object]) }
	text := func(s string) *string {
		if s = strings.TrimSpace(s); s == "" {
			return nil
		}
		return &s
	}
	for _, c := range by["Territory2Type"] {
		id, err := newID("Territory2Type")
		if err != nil {
			return err
		}
		var priority *int
		if v, err := strconv.Atoi(strings.TrimSpace(c.Node.Value("priority"))); err == nil {
			priority = &v
		}
		if _, err = tx.Exec(ctx, `insert into sc_setup.territory2_types(id,tenant_id,master_label,developer_name,description,priority)
			values($1,$2,$3,$4,$5,coalesce($6,(select coalesce(max(priority),0)+1 from sc_setup.territory2_types where tenant_id=$2)))
			on conflict(tenant_id,lower(developer_name)) do update set master_label=excluded.master_label,description=excluded.description,
			 priority=coalesce($6,sc_setup.territory2_types.priority)`, id, tenant, territoryLabel(c.Node), c.FullName, text(c.Node.Value("description")), priority); err != nil {
			return territoryProblem(c, err)
		}
	}
	for _, c := range by["Territory2Model"] {
		id, err := newID("Territory2Model")
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `insert into sc_setup.territory2_models(id,tenant_id,name,developer_name,description) values($1,$2,$3,$4,$5)
			on conflict(tenant_id,lower(developer_name)) do update set name=excluded.name,description=excluded.description`,
			id, tenant, territoryLabel(c.Node), c.FullName, text(c.Node.Value("description"))); err != nil {
			return territoryProblem(c, err)
		}
	}
	var active string
	rebuild := false
	if len(by["Territory2"]) > 0 {
		if err := tx.QueryRow(ctx, "SELECT developer_name FROM sc_setup.territory2_models WHERE tenant_id=$1 AND state='Active' FOR UPDATE", tenant).Scan(&active); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	for _, c := range by["Territory2"] {
		model, name, _ := strings.Cut(c.FullName, ".")
		id, err := newID("Territory2")
		if err != nil {
			return err
		}
		levels := make([]any, len(territoryLevelTags))
		for i, tag := range territoryLevelTags {
			levels[i] = text(c.Node.Value(tag[0]))
		}
		var stored string
		args := append([]any{id, tenant, territoryLabel(c.Node), name, text(c.Node.Value("description")), model, strings.TrimSpace(c.Node.Value("territory2Type"))}, levels...)
		if err = tx.QueryRow(ctx, `insert into sc_setup.territory2(id,tenant_id,name,developer_name,description,territory2_model_id,territory2_type_id,
			 account_access_level,opportunity_access_level,case_access_level,contact_access_level)
			select $1,$2,$3,$4,$5,m.id,t.id,coalesce($8,'Read'),coalesce($9,'None'),coalesce($10,'None'),coalesce($11,'None')
			from sc_setup.territory2_models m, sc_setup.territory2_types t
			where m.tenant_id=$2 and lower(m.developer_name)=lower($6) and t.tenant_id=$2 and lower(t.developer_name)=lower($7)
			on conflict(tenant_id,territory2_model_id,lower(developer_name)) do update set name=excluded.name,description=excluded.description,territory2_type_id=excluded.territory2_type_id,
			 account_access_level=coalesce($8,sc_setup.territory2.account_access_level),opportunity_access_level=coalesce($9,sc_setup.territory2.opportunity_access_level),
			 case_access_level=coalesce($10,sc_setup.territory2.case_access_level),contact_access_level=coalesce($11,sc_setup.territory2.contact_access_level)
			returning id`, args...).Scan(&stored); err != nil {
			return territoryProblem(c, err)
		}
		if stored != id {
			// The territory existed: its groups take the new label.
			if _, err = tx.Exec(ctx, "update sc_setup.groups set name=$3 where tenant_id=$1 and territory2_id=$2", tenant, stored, groupName(territoryLabel(c.Node))); err != nil {
				return err
			}
			continue
		}
		rebuild = rebuild || strings.EqualFold(model, active)
		for _, kind := range []string{"Territory", "TerritoryAndSubordinates"} {
			gid, err := recordid.New("00G")
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "insert into sc_setup.groups(id,tenant_id,name,type,territory2_id) values($1,$2,$3,$4,$5)", gid, tenant, groupName(territoryLabel(c.Node)), kind, id); err != nil {
				return err
			}
		}
	}
	for _, c := range by["Territory2"] {
		model, name, _ := strings.Cut(c.FullName, ".")
		tag, err := tx.Exec(ctx, `update sc_setup.territory2 t set parent_territory2_id=p.id
            from sc_setup.territory2_models tm left join sc_setup.territory2 p on p.tenant_id=tm.tenant_id and p.territory2_model_id=tm.id and lower(p.developer_name)=lower($3) where tm.tenant_id=t.tenant_id and tm.id=t.territory2_model_id and t.tenant_id=$1 and lower(tm.developer_name)=lower($2) and lower(t.developer_name)=lower($4) and t.parent_territory2_id is distinct from p.id`,
			tenant, model, strings.TrimSpace(c.Node.Value("parentTerritory")), name)
		rebuild = rebuild || (tag.RowsAffected() > 0 && strings.EqualFold(model, active))
		if err != nil {
			return territoryProblem(c, err)
		}
	}
	if len(by["Territory2"]) > 0 {
		var cycle bool
		if err := tx.QueryRow(ctx, `with recursive up(start,id,depth) as (select id,parent_territory2_id,1 from sc_setup.territory2 where tenant_id=$1 and parent_territory2_id is not null
			 union all select up.start,t.parent_territory2_id,up.depth+1 from up join sc_setup.territory2 t on t.tenant_id=$1 and t.id=up.id where t.parent_territory2_id is not null and up.depth<1000)
			select exists(select from up where id=start)`, tenant).Scan(&cycle); err != nil {
			return err
		}
		if cycle {
			return errors.New("the deployed territories form a cycle through parentTerritory")
		}
	}
	var snap *metadata.Snapshot
	for _, c := range by["Territory2Rule"] {
		model, name, _ := strings.Cut(c.FullName, ".")
		items := territoryRuleItems(c.Node)
		active := truthy(c.Node.Value("active"))
		if active {
			if snap == nil {
				loaded, err := metadata.LoadSnapshot(ctx, tx, tenant)
				if err != nil {
					return err
				}
				snap = &loaded
			}
			active = records.CheckTerritoryRule(snap, name, c.Node.Value("booleanFilter"), items) == nil
		}
		id, err := newID("ObjectTerritory2AssignmentRule")
		if err != nil {
			return err
		}
		var stored string
		if err = tx.QueryRow(ctx, `insert into sc_setup.object_territory2_assignment_rules(id,tenant_id,master_label,developer_name,territory2_model_id,is_active,boolean_filter)
			select $1,$2,$3,$4,m.id,$6,$7 from sc_setup.territory2_models m where m.tenant_id=$2 and lower(m.developer_name)=lower($5)
			on conflict(tenant_id,territory2_model_id,lower(developer_name)) do update set master_label=excluded.master_label,is_active=excluded.is_active,boolean_filter=excluded.boolean_filter
			returning id`, id, tenant, territoryLabel(c.Node), name, model, active, text(c.Node.Value("booleanFilter"))).Scan(&stored); err != nil {
			return territoryProblem(c, err)
		}
		if _, err = tx.Exec(ctx, "delete from sc_setup.object_territory2_assignment_rule_items where tenant_id=$1 and rule_id=$2", tenant, stored); err != nil {
			return err
		}
		for i, item := range items {
			itemID, err := newID("ObjectTerritory2AssignmentRuleItem")
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "insert into sc_setup.object_territory2_assignment_rule_items(id,tenant_id,rule_id,field,operation,value,sort_order) values($1,$2,$3,$4,$5,$6,$7)",
				itemID, tenant, stored, item.Field, item.Operation, text(item.Value), i+1); err != nil {
				return territoryProblem(c, err)
			}
		}
	}
	for _, c := range by["Territory2"] {
		model, name, _ := strings.Cut(c.FullName, ".")
		if _, err := tx.Exec(ctx, `delete from sc_setup.rule_territory2_associations a using sc_setup.territory2 x join sc_setup.territory2_models m on m.tenant_id=x.tenant_id and m.id=x.territory2_model_id
			where a.tenant_id=$1 and x.tenant_id=$1 and a.territory2_id=x.id and lower(m.developer_name)=lower($2) and lower(x.developer_name)=lower($3)`, tenant, model, name); err != nil {
			return err
		}
		for _, a := range named(c.Node, "ruleAssociations") {
			id, err := newID("RuleTerritory2Association")
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `insert into sc_setup.rule_territory2_associations(id,tenant_id,rule_id,territory2_id,is_inherited)
				select $1,$2,r.id,x.id,$6 from sc_setup.territory2 x join sc_setup.territory2_models m on m.tenant_id=x.tenant_id and m.id=x.territory2_model_id
				join sc_setup.object_territory2_assignment_rules r on r.tenant_id=x.tenant_id and r.territory2_model_id=m.id and lower(r.developer_name)=lower($5)
				where x.tenant_id=$2 and lower(m.developer_name)=lower($3) and lower(x.developer_name)=lower($4) on conflict(tenant_id,rule_id,territory2_id) do nothing`,
				id, tenant, model, name, strings.TrimSpace(a.Value("ruleName")), truthy(a.Value("inherited")))
			if err != nil {
				return territoryProblem(c, err)
			}
			if tag.RowsAffected() == 0 {
				return fmt.Errorf("%s: no Territory2Rule named %s found in %s", c.FullName, strings.TrimSpace(a.Value("ruleName")), model)
			}
		}
	}
	if rebuild {
		return records.RebuildSharing(ctx, tx, tenant)
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// groupName is a label cut to the 40 characters of Group.Name.
func groupName(label string) string {
	if r := []rune(label); len(r) > 40 {
		return string(r[:40])
	}
	return label
}

// territoryProblem names the component a write failed for.
func territoryProblem(c mdapi.Component, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s %s: its territory model or territory type was not found", c.Type, c.FullName)
	}
	return fmt.Errorf("%s %s: %w", c.Type, c.FullName, err)
}

// destructiveTerritory deletes a territory component from the tables and its
// stored file. An active model, a type in use and a territory with child
// territories are refused, as the record APIs refuse them.
func destructiveTerritory(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	model, name, _ := strings.Cut(c.FullName, ".")
	var find, refuse, reason string
	args := []any{s.Tenant, model}
	switch c.Type {
	case "Territory2Type":
		find = "select id from sc_setup.territory2_types where tenant_id=$1 and lower(developer_name)=lower($2)"
		refuse, reason = "select from sc_setup.territory2 where tenant_id=$1 and territory2_type_id=$2", "territories use this territory type"
	case "Territory2Model":
		find = "select id from sc_setup.territory2_models where tenant_id=$1 and lower(developer_name)=lower($2)"
		refuse, reason = "select from sc_setup.territory2_models where tenant_id=$1 and id=$2 and state='Active'", "archive the active territory model before deleting it"
	case "Territory2":
		find, args = "select x.id"+fmt.Sprintf(territoryInModel, "territory2"), append(args, name)
		refuse, reason = "select from sc_setup.territory2 where tenant_id=$1 and parent_territory2_id=$2", "the territory has child territories"
	default:
		find, args = "select x.id"+fmt.Sprintf(territoryInModel, "object_territory2_assignment_rules"), append(args, name)
	}
	var id string
	err := s.Tx.QueryRow(ctx, find, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return missingComponent(c)
	}
	if err == nil && (c.Type == "Territory2" || c.Type == "Territory2Rule") {
		// D82-03: what belongs to an archived model can't be changed.
		var archived bool
		if archived, err = s.territoryExists(ctx, "select from sc_setup.territory2_models where tenant_id=$1 and lower(developer_name)=lower($2) and state='Archived'", model); err == nil && archived {
			return failure(c, "The territory model "+model+" is archived and can't be changed.")
		}
	}
	if err == nil && refuse != "" {
		var blocked bool
		if blocked, err = s.territoryExists(ctx, refuse, id); err == nil && blocked {
			return failure(c, "Cannot delete "+c.FullName+": "+reason+".")
		}
	}
	if err != nil {
		return failure(c, err.Error())
	}
	table := map[string]string{"Territory2Type": "territory2_types", "Territory2Model": "territory2_models", "Territory2": "territory2", "Territory2Rule": "object_territory2_assignment_rules"}[c.Type]
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		for _, uses := range []string{"sc_sharing.shares", "sc_setup.group_members"} {
			if _, err := tx.Exec(ctx, "delete from "+uses+` where tenant_id=$1 and user_or_group_id in (select g.id from sc_setup.groups g join sc_setup.territory2 t on t.tenant_id=g.tenant_id and t.id=g.territory2_id
				where g.tenant_id=$1 and (t.id=$2 or t.territory2_model_id=$2))`, s.Tenant, id); err != nil {
				return false, false, err
			}
		}
		if _, err := tx.Exec(ctx, "delete from sc_setup."+table+" where tenant_id=$1 and id=$2", s.Tenant, id); err != nil {
			return false, false, err
		}
		stored := "type=$2 and lower(full_name)=lower($3)"
		if c.Type == "Territory2Model" {
			stored = "(" + stored + " or type in ('Territory2','Territory2Rule') and starts_with(lower(full_name),lower($3)||'.'))"
		}
		if _, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and "+stored, s.Tenant, c.Type, c.FullName); err != nil {
			return false, false, err
		}
		if c.Type == "Territory2" {
			var active bool
			if err := tx.QueryRow(ctx, "SELECT state='Active' FROM sc_setup.territory2_models WHERE tenant_id=$1 AND lower(developer_name)=lower($2)", s.Tenant, model).Scan(&active); err != nil {
				return false, false, err
			}
			if active {
				return true, false, records.RebuildSharing(ctx, tx, s.Tenant)
			}
		}
		return true, false, nil
	}}
}
