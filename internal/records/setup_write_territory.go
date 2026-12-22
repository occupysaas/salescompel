package records

import (
	"maps"
	"regexp"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// Plan 82 setup writes: territory models, types, territories and their
// associations and rules (docs/compat/plan-82-territories.md). A change that
// moves what a user can reach rebuilds the sharing closure in the same
// transaction, as role and group writes do (shr-05).

// territoryGroupTypes are the system groups every territory owns (D82-05).
var territoryGroupTypes = []string{"Territory", "TerritoryAndSubordinates"}

// developerNameShape is the documented shape of a DeveloperName: it starts
// with a letter, holds letters, digits and single underscores and doesn't
// end with an underscore.
var developerNameShape = regexp.MustCompile(`^[A-Za-z](_?[A-Za-z0-9])*$`)

// territoryDefaults are the values a create may leave out (D82-02).
var territoryDefaults = map[string]map[string]any{
	"Territory2":                     {"AccountAccessLevel": "Read", "OpportunityAccessLevel": "None", "CaseAccessLevel": "None", "ContactAccessLevel": "None"},
	"ObjectTerritory2Association":    {"AssociationCause": metadata.TerritoryManual},
	"ObjectTerritory2AssignmentRule": {"ObjectType": "Account"},
}

func (w setupWriter) territoryWrite(op, object, id string, data map[string]any) (string, error) {
	var keep string
	if op == "create" {
		if object == "UserTerritory2Association" || object == "ObjectTerritory2Association" {
			var err error
			if keep, data, err = w.loadID(object, data); err != nil {
				return "", err
			}
		}
		// Imported rules can be inactive or absent here. Keep their placements
		// independent of local reconciliation.
		if w.p.Load && object == "ObjectTerritory2Association" && data["AssociationCause"] == metadata.TerritoryByRule {
			data["AssociationCause"] = metadata.TerritoryManual
		}
		for field, value := range territoryDefaults[object] {
			if v, ok := data[field]; !ok || v == nil {
				data[field] = value
			}
		}
	}
	if op != "delete" {
		if err := Validate(w.p, object, data, op == "create"); err != nil {
			return "", err
		}
		if name, ok := data["DeveloperName"].(string); ok && !developerNameShape.MatchString(name) {
			return "", fieldProblem(integrityCode, "The developer name can only contain underscores and alphanumeric characters. It must begin with a letter, not end with an underscore and not contain two consecutive underscores.", "DeveloperName")
		}
	}
	switch object {
	case "Territory2Model":
		return w.territoryModel(op, id, data)
	case "Territory2Type":
		return w.territoryType(op, id, data)
	case "Territory2":
		return w.territory(op, id, data)
	case "UserTerritory2Association":
		return w.userTerritory(op, id, keep, data)
	case "ObjectTerritory2Association":
		return w.objectTerritory(op, id, keep, data)
	case "ObjectTerritory2AssignmentRule":
		return w.territoryRule(op, id, data)
	case "ObjectTerritory2AssignmentRuleItem":
		return w.territoryRuleItem(op, id, data)
	}
	return w.ruleTerritory(op, id, data)
}

// uniqueDeveloperName refuses a DeveloperName another row of table has,
// within scope when scopeColumn is set.
func (w setupWriter) uniqueDeveloperName(table, scopeColumn, scope, id string, data map[string]any) error {
	name, ok := data["DeveloperName"].(string)
	if !ok {
		return nil
	}
	query, args := "SELECT id FROM sc_setup."+table+" WHERE tenant_id=$1 AND lower(developer_name)=lower($2) AND id<>$3", []any{name, id}
	if scopeColumn != "" {
		query, args = query+" AND "+scopeColumn+"=$4", append(args, scope)
	}
	return w.duplicate(query, args...)
}

// text reads one column of a setup row by ID; a missing row is NOT_FOUND.
func (w setupWriter) text(table, column, id string) (string, error) {
	var v *string
	if err := w.db.QueryRow(w.ctx, "SELECT "+column+"::text FROM sc_setup."+table+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", w.p.Tenant, id).Scan(&v); err != nil {
		return "", dbError(err)
	}
	if v == nil {
		return "", nil
	}
	return *v, nil
}

func (w setupWriter) exists(query string, args ...any) (bool, error) {
	var found bool
	err := w.db.QueryRow(w.ctx, "SELECT EXISTS("+query+")", append([]any{w.p.Tenant}, args...)...).Scan(&found)
	return found, dbError(err)
}

// dropTerritoryGroupUses removes the manual shares and memberships that name
// the groups of the territories selected by condition ($1 tenant, $2 id);
// neither has a foreign key to the group.
func (w setupWriter) dropTerritoryGroupUses(condition, id string) error {
	for _, table := range []string{"sc_sharing.shares", "sc_setup.group_members"} {
		if _, err := w.db.Exec(w.ctx, "DELETE FROM "+table+" WHERE tenant_id=$1 AND user_or_group_id IN (SELECT id FROM sc_setup.groups WHERE tenant_id=$1 AND "+condition+")", w.p.Tenant, id); err != nil {
			return dbError(err)
		}
	}
	return nil
}

func (w setupWriter) territoryModel(op, id string, data map[string]any) (string, error) {
	switch op {
	case "create":
		if err := w.uniqueDeveloperName("territory2_models", "", "", "", data); err != nil {
			return "", err
		}
		return insertRecord(w.ctx, w.db, w.p, maskSetupWrite, "Territory2Model", data, "", nil)
	case "update":
		state, err := w.text("territory2_models", "state", id)
		if err != nil {
			return "", err
		}
		if err = w.uniqueDeveloperName("territory2_models", "", "", id, data); err != nil {
			return "", err
		}
		next, _ := data["State"].(string)
		var extra map[string]any
		switch {
		case state == metadata.TerritoryArchived:
			return "", invalid("INVALID_OPERATION", "An archived territory model can't be changed.")
		case next == "" || next == state:
			next = state
		case state == metadata.TerritoryPlanning && next == metadata.TerritoryActive:
			// D82-03: one active model.
			if busy, err := w.exists("SELECT FROM sc_setup.territory2_models WHERE tenant_id=$1 AND state='Active'"); err != nil {
				return "", err
			} else if busy {
				return "", fieldProblem("INVALID_OPERATION", "Another territory model is active. Archive it before activating this one.", "State")
			}
			extra = map[string]any{"activated_date": time.Now().UTC()}
		case state == metadata.TerritoryActive && next == metadata.TerritoryArchived:
			extra = map[string]any{"deactivated_date": time.Now().UTC()}
		default:
			return "", fieldProblem("INVALID_OPERATION", "A territory model can go from Planning to Active and from Active to Archived only.", "State")
		}
		if err = updateRecord(w.ctx, w.db, w.p, maskSetupWrite, "Territory2Model", id, data, extra); err != nil {
			return "", err
		}
		if next != state {
			return id, w.rebuild()
		}
		return id, nil
	}
	state, err := w.text("territory2_models", "state", id)
	if err != nil {
		return "", err
	}
	if state == metadata.TerritoryActive {
		return "", invalid("DELETE_FAILED", "Archive the active territory model before deleting it.")
	}
	if err = w.dropTerritoryGroupUses("territory2_id IN (SELECT id FROM sc_setup.territory2 WHERE tenant_id=$1 AND territory2_model_id=$2)", id); err != nil {
		return "", err
	}
	if err = removeRecord(w.ctx, w.db, w.p, "Territory2Model", id); err != nil {
		return "", err
	}
	return id, nil
}

func (w setupWriter) territoryType(op, id string, data map[string]any) (string, error) {
	if op == "delete" {
		if used, err := w.exists("SELECT FROM sc_setup.territory2 WHERE tenant_id=$1 AND territory2_type_id=$2", id); err != nil {
			return "", err
		} else if used {
			return "", invalid("DELETE_FAILED", "Cannot delete a territory type that territories use.")
		}
		return id, removeRecord(w.ctx, w.db, w.p, "Territory2Type", id)
	}
	if err := w.uniqueDeveloperName("territory2_types", "", "", id, data); err != nil {
		return "", err
	}
	if priority, ok := data["Priority"]; ok && priority != nil {
		if err := w.duplicate("SELECT id FROM sc_setup.territory2_types WHERE tenant_id=$1 AND priority=$2 AND id<>$3", priority, id); err != nil {
			return "", err
		}
	}
	if op == "create" {
		return insertRecord(w.ctx, w.db, w.p, maskSetupWrite, "Territory2Type", data, "", nil)
	}
	return id, updateRecord(w.ctx, w.db, w.p, maskSetupWrite, "Territory2Type", id, data, nil)
}

// openModel refuses a change inside an archived model (D82-03).
func (w setupWriter) openModel(model string) error {
	state, err := w.text("territory2_models", "state", model)
	if err != nil {
		return err
	}
	if state == metadata.TerritoryArchived {
		return invalid("INVALID_OPERATION", "An archived territory model can't be changed.")
	}
	return nil
}

// openTerritory refuses a change to what belongs to a territory of an
// archived model.
func (w setupWriter) openTerritory(territory string) error {
	model, err := w.text("territory2", "territory2_model_id", territory)
	if err != nil {
		return err
	}
	return w.openModel(model)
}

// loadID takes the source ID a data load sends with a user or account
// assignment, so the row keeps it (D82-14). Outside a load an Id stays in the data and is
// refused as read-only.
func (w setupWriter) loadID(object string, data map[string]any) (string, map[string]any, error) {
	o, err := w.p.Catalog.Object(object)
	if err != nil {
		return "", nil, err
	}
	data = maps.Clone(data)
	id, err := takeLoadID(w.p, o, data)
	return id, data, err
}

// openVia refuses a change to the row id of table whose column names a
// territory (rule false) or a rule of an archived model.
func (w setupWriter) openVia(table, column, id string, rule bool) error {
	owner, err := w.text(table, column, id)
	if err != nil {
		return err
	}
	if rule {
		return w.openRule(owner)
	}
	return w.openTerritory(owner)
}

func (w setupWriter) rebuildActiveModel(model string) error {
	state, err := w.text("territory2_models", "state", model)
	if err != nil || state != metadata.TerritoryActive {
		return err
	}
	return w.rebuild()
}

func (w setupWriter) rebuildMemberTerritory(territory string) error {
	model, err := w.text("territory2", "territory2_model_id", territory)
	if err != nil {
		return err
	}
	return w.rebuildActiveModel(model)
}

func (w setupWriter) territory(op, id string, data map[string]any) (string, error) {
	if op == "delete" {
		if err := w.openTerritory(id); err != nil {
			return "", err
		}
		if parent, err := w.exists("SELECT FROM sc_setup.territory2 WHERE tenant_id=$1 AND parent_territory2_id=$2", id); err != nil {
			return "", err
		} else if parent {
			return "", invalid("DELETE_FAILED", "Cannot delete a territory that has child territories.")
		}
		model, err := w.text("territory2", "territory2_model_id", id)
		if err != nil {
			return "", err
		}
		if err := w.dropTerritoryGroupUses("territory2_id=$2", id); err != nil {
			return "", err
		}
		if err := removeRecord(w.ctx, w.db, w.p, "Territory2", id); err != nil {
			return "", err
		}
		return id, w.rebuildActiveModel(model)
	}
	var model string
	var err error
	if op == "create" {
		model, err = w.reference(data, "Territory2ModelId", "Territory2Model")
	} else {
		model, err = w.text("territory2", "territory2_model_id", id)
	}
	if err == nil {
		err = w.openModel(model)
	}
	if err != nil {
		return "", err
	}
	if _, err = w.reference(data, "Territory2TypeId", "Territory2Type"); err != nil {
		return "", err
	}
	if _, err = w.reference(data, "ForecastUserId", "User"); err != nil {
		return "", err
	}
	parent, err := w.reference(data, "ParentTerritory2Id", "Territory2")
	if err != nil {
		return "", err
	}
	if parent != "" {
		// The parent is in the same model and not the territory or one below it.
		var bad bool
		if err = w.db.QueryRow(w.ctx, `WITH RECURSIVE up(id) AS (SELECT $2::varchar UNION SELECT t.parent_territory2_id FROM up JOIN sc_setup.territory2 t ON t.tenant_id=$1 AND t.id=up.id WHERE t.parent_territory2_id IS NOT NULL)
			SELECT EXISTS(SELECT FROM up WHERE id=$3) OR NOT EXISTS(SELECT FROM sc_setup.territory2 WHERE tenant_id=$1 AND id=$2 AND territory2_model_id=$4)`, w.p.Tenant, parent, id, model).Scan(&bad); err != nil {
			return "", dbError(err)
		}
		if bad {
			return "", fieldProblem(integrityCode, "The parent must be another territory of the same model that is not below this territory.", "ParentTerritory2Id")
		}
	}
	if err = w.uniqueDeveloperName("territory2", "territory2_model_id", model, id, data); err != nil {
		return "", err
	}
	if op == "update" {
		changed := false
		if _, set := data["ParentTerritory2Id"]; set {
			old, err := w.text("territory2", "parent_territory2_id", id)
			if err != nil {
				return "", err
			}
			changed = old != parent
		}
		if err = updateRecord(w.ctx, w.db, w.p, maskSetupWrite, "Territory2", id, data, nil); err != nil {
			return "", err
		}
		if v, ok := data["Name"]; ok {
			if _, err = w.db.Exec(w.ctx, "UPDATE sc_setup.groups SET name=$3 WHERE tenant_id=$1 AND territory2_id=$2", w.p.Tenant, id, roleGroupName(v)); err != nil {
				return "", dbError(err)
			}
		}
		if !changed {
			return id, nil
		}
		return id, w.rebuildActiveModel(model)
	}
	if id, err = insertRecord(w.ctx, w.db, w.p, maskSetupWrite, "Territory2", data, "", nil); err != nil {
		return "", err
	}
	for _, kind := range territoryGroupTypes {
		gid, err := recordid.New("00G")
		if err != nil {
			return "", dbError(err)
		}
		if _, err = w.db.Exec(w.ctx, "INSERT INTO sc_setup.groups(id,tenant_id,name,type,territory2_id) VALUES($1,$2,$3,$4,$5)", gid, w.p.Tenant, roleGroupName(data["Name"]), kind, id); err != nil {
			return "", dbError(err)
		}
	}
	return id, w.rebuildActiveModel(model)
}

func (w setupWriter) userTerritory(op, id, keep string, data map[string]any) (string, error) {
	if op != "create" {
		if err := w.openVia("user_territory2_associations", "territory2_id", id, false); err != nil {
			return "", err
		}
	}
	switch op {
	case "update":
		return id, updateRecord(w.ctx, w.db, w.p, maskSetupWrite, "UserTerritory2Association", id, data, nil)
	case "delete":
		territory, err := w.text("user_territory2_associations", "territory2_id", id)
		if err != nil {
			return "", err
		}
		if err := removeRecord(w.ctx, w.db, w.p, "UserTerritory2Association", id); err != nil {
			return "", err
		}
		return id, w.rebuildMemberTerritory(territory)
	}
	user, err := w.reference(data, "UserId", "User")
	if err != nil {
		return "", err
	}
	territory, err := w.reference(data, "Territory2Id", "Territory2")
	if err != nil {
		return "", err
	}
	if err = w.openTerritory(territory); err != nil {
		return "", err
	}
	if err = w.duplicate("SELECT id FROM sc_setup.user_territory2_associations WHERE tenant_id=$1 AND user_id=$2 AND territory2_id=$3", user, territory); err != nil {
		return "", err
	}
	if id, err = insertRecord(w.ctx, w.db, w.p, maskSetupWrite, "UserTerritory2Association", data, keep, nil); err != nil {
		return "", err
	}
	return id, w.rebuildMemberTerritory(territory)
}

// objectTerritory assigns an account to a territory by hand, or removes any
// assignment (D82-06). The access predicate reads the row directly, so
// nothing is rebuilt.
func (w setupWriter) objectTerritory(op, id, keep string, data map[string]any) (string, error) {
	if op == "delete" {
		if err := w.openVia("object_territory2_associations", "territory2_id", id, false); err != nil {
			return "", err
		}
		return id, removeRecord(w.ctx, w.db, w.p, "ObjectTerritory2Association", id)
	}
	raw, _ := data["ObjectId"].(string)
	account, err := w.p.Catalog.Object("Account")
	if err != nil {
		return "", err
	}
	object, err := recordid.Normalize(account.Prefix, raw)
	if err != nil {
		if len(raw) >= 3 {
			if _, shape := recordid.Normalize(raw[:3], raw); shape == nil {
				return "", fieldProblem(integrityCode, "Only accounts can be assigned to a territory.", "ObjectId")
			}
		}
		return "", malformedID("ObjectId", raw)
	}
	if found, err := w.exists("SELECT FROM "+account.TableSQL()+" WHERE tenant_id=$1 AND id=$2", object); err != nil {
		return "", err
	} else if !found {
		return "", crossReference("ObjectId")
	}
	data["ObjectId"] = object
	territory, err := w.reference(data, "Territory2Id", "Territory2")
	if err != nil {
		return "", err
	}
	if err = w.openTerritory(territory); err != nil {
		return "", err
	}
	if err = w.duplicate("SELECT id FROM sc_setup.object_territory2_associations WHERE tenant_id=$1 AND object_id=$2 AND territory2_id=$3", object, territory); err != nil {
		return "", err
	}
	return insertRecord(w.ctx, w.db, w.p, maskSetupWrite, "ObjectTerritory2Association", data, keep, nil)
}
