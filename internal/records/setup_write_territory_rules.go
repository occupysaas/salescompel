package records

// The writes of territory assignment rules, their items and their territory
// links (Plan 82, D82-09).

// openRule refuses a change to what belongs to a rule of an archived model.
func (w setupWriter) openRule(rule string) error {
	model, err := w.text("object_territory2_assignment_rules", "territory2_model_id", rule)
	if err != nil {
		return err
	}
	return w.openModel(model)
}

func (w setupWriter) territoryRule(op, id string, data map[string]any) (string, error) {
	if op == "delete" {
		if err := w.openRule(id); err != nil {
			return "", err
		}
		return id, removeRecord(w.ctx, w.db, w.p, "ObjectTerritory2AssignmentRule", id)
	}
	if v, ok := data["ObjectType"].(string); ok && v != "Account" {
		return "", fieldProblem(integrityCode, "Territory assignment rules are supported for accounts only.", "ObjectType")
	}
	var model string
	var err error
	if op == "create" {
		model, err = w.reference(data, "Territory2ModelId", "Territory2Model")
	} else {
		model, err = w.text("object_territory2_assignment_rules", "territory2_model_id", id)
	}
	if err == nil {
		err = w.openModel(model)
	}
	if err == nil {
		err = w.uniqueDeveloperName("object_territory2_assignment_rules", "territory2_model_id", model, id, data)
	}
	if err != nil {
		return "", err
	}
	if op == "create" {
		// A rule created active must be one the evaluation can build, like
		// any other change to an active rule.
		if id, err = insertRecord(w.ctx, w.db, w.p, maskSetupWrite, "ObjectTerritory2AssignmentRule", data, "", nil); err != nil {
			return "", err
		}
		return id, w.usableRule(id)
	}
	if err = updateRecord(w.ctx, w.db, w.p, maskSetupWrite, "ObjectTerritory2AssignmentRule", id, data, nil); err != nil {
		return "", err
	}
	return id, w.usableRule(id)
}

// usableRule refuses a change that leaves an active rule the evaluation
// can't build, so a rule that runs is always one that can (fail closed).
func (w setupWriter) usableRule(rule string) error {
	if active, err := w.text("object_territory2_assignment_rules", "is_active", rule); err != nil || active != "true" {
		return err
	}
	rules, err := loadTerritoryRules(w.ctx, w.db, w.p.Tenant, rule)
	if err != nil {
		return err
	}
	if _, err = planTerritoryRules(w.p, rules); err != nil {
		return invalid(integrityCode, "The territory assignment rule can't be evaluated: "+err.Error())
	}
	return nil
}

func (w setupWriter) territoryRuleItem(op, id string, data map[string]any) (string, error) {
	var rule string
	var err error
	if op == "create" {
		rule, err = w.reference(data, "RuleId", "ObjectTerritory2AssignmentRule")
	} else {
		rule, err = w.text("object_territory2_assignment_rule_items", "rule_id", id)
	}
	if err == nil {
		err = w.openRule(rule)
	}
	if err != nil {
		return "", err
	}
	if op == "delete" {
		if err = removeRecord(w.ctx, w.db, w.p, "ObjectTerritory2AssignmentRuleItem", id); err != nil {
			return "", err
		}
		return id, w.usableRule(rule)
	}
	if order, ok := data["SortOrder"]; ok && order != nil {
		if err = w.duplicate("SELECT id FROM sc_setup.object_territory2_assignment_rule_items WHERE tenant_id=$1 AND rule_id=$2 AND sort_order=$3 AND id<>$4", rule, order, id); err != nil {
			return "", err
		}
	}
	if op == "create" {
		var count int
		if err = w.db.QueryRow(w.ctx, "SELECT count(*) FROM sc_setup.object_territory2_assignment_rule_items WHERE tenant_id=$1 AND rule_id=$2", w.p.Tenant, rule).Scan(&count); err != nil {
			return "", dbError(err)
		}
		if count >= maxTerritoryRuleItems {
			return "", invalid("LIMIT_EXCEEDED", "A territory assignment rule can have up to 10 rule items.")
		}
		id, err = insertRecord(w.ctx, w.db, w.p, maskSetupWrite, "ObjectTerritory2AssignmentRuleItem", data, "", nil)
	} else {
		err = updateRecord(w.ctx, w.db, w.p, maskSetupWrite, "ObjectTerritory2AssignmentRuleItem", id, data, nil)
	}
	if err != nil {
		return "", err
	}
	return id, w.usableRule(rule)
}

func (w setupWriter) ruleTerritory(op, id string, data map[string]any) (string, error) {
	if op != "create" {
		if err := w.openVia("rule_territory2_associations", "rule_id", id, true); err != nil {
			return "", err
		}
	}
	switch op {
	case "update":
		return id, updateRecord(w.ctx, w.db, w.p, maskSetupWrite, "RuleTerritory2Association", id, data, nil)
	case "delete":
		return id, removeRecord(w.ctx, w.db, w.p, "RuleTerritory2Association", id)
	}
	rule, err := w.reference(data, "RuleId", "ObjectTerritory2AssignmentRule")
	if err != nil {
		return "", err
	}
	territory, err := w.reference(data, "Territory2Id", "Territory2")
	if err != nil {
		return "", err
	}
	if err = w.openRule(rule); err != nil {
		return "", err
	}
	if same, err := w.exists(`SELECT FROM sc_setup.object_territory2_assignment_rules r JOIN sc_setup.territory2 t ON t.tenant_id=r.tenant_id AND t.territory2_model_id=r.territory2_model_id
		WHERE r.tenant_id=$1 AND r.id=$2 AND t.id=$3`, rule, territory); err != nil {
		return "", err
	} else if !same {
		return "", fieldProblem(integrityCode, "The rule and the territory must belong to the same territory model.", "Territory2Id")
	}
	if err = w.duplicate("SELECT id FROM sc_setup.rule_territory2_associations WHERE tenant_id=$1 AND rule_id=$2 AND territory2_id=$3", rule, territory); err != nil {
		return "", err
	}
	return insertRecord(w.ctx, w.db, w.p, maskSetupWrite, "RuleTerritory2Association", data, "", nil)
}
