package load

import (
	"encoding/json"
	"strconv"
)

// Plan 82 (D82-14): territory models, types and territories are natural-key
// objects. A row maps to the target's row with the same DeveloperName (a
// territory within its model), which is what a metadata deploy before the
// load creates; a row without one is created. Models are created in
// Planning: the load never activates a model. User and account assignments
// then load as records through the ID map. Assignment rules, their items and
// their territory links move as metadata.

var (
	territoryAccountLevels = map[string]bool{"Read": true, "Edit": true, "All": true}
	territoryChildLevels   = map[string]bool{"None": true, "Read": true, "Edit": true}
)

// mapped resolves a source ID to the target ID of object.
func (u *userPhase) mapped(source, object string) (string, bool, error) {
	if source == "" {
		return "", false, nil
	}
	target, kind, ok, err := u.ids.Lookup(u.ctx, u.tx, source)
	return target, ok && kind == object, err
}

// keyed maps row to an existing target row, or creates it from data.
func (u *userPhase) keyed(row map[string]string, object, query string, args []any, data func() map[string]any) (created string, err error) {
	if known, err := u.known(row["id"]); err != nil || known {
		return "", err
	}
	if ok, err := u.match(row["id"], object, query, args...); err != nil || ok {
		return "", err
	}
	if created, err = u.ops.Create(u.ctx, object, data()); err != nil {
		return "", err
	}
	return created, u.ids.Bind(u.ctx, u.tx, row["id"], object, created)
}

func (u *userPhase) territories() error {
	models, err := u.rows("Territory2Model")
	if err != nil {
		return err
	}
	for _, r := range models {
		if _, err = u.keyed(r, "Territory2Model", "SELECT id FROM sc_setup.territory2_models WHERE tenant_id=$1 AND lower(developer_name)=lower($2)", []any{r["developername"]}, func() map[string]any {
			return optional(map[string]any{"Name": clip(firstNonEmpty(r["name"], r["developername"]), 80), "DeveloperName": r["developername"]}, "Description", clip(r["description"], 255))
		}); err != nil {
			return err
		}
	}
	kinds, err := u.rows("Territory2Type")
	if err != nil {
		return err
	}
	for _, r := range kinds {
		if _, err = u.keyed(r, "Territory2Type", "SELECT id FROM sc_setup.territory2_types WHERE tenant_id=$1 AND lower(developer_name)=lower($2)", []any{r["developername"]}, func() map[string]any {
			// Priorities are unique; a missing or taken one gets the next free.
			priority, perr := strconv.Atoi(r["priority"])
			var next int
			var taken bool
			if err = u.tx.QueryRow(u.ctx, "SELECT coalesce(max(priority),0)+1,coalesce(bool_or(priority=$2),false) FROM sc_setup.territory2_types WHERE tenant_id=$1", u.l.opts.Tenant, priority).Scan(&next, &taken); err != nil || perr != nil || taken {
				priority = next
			}
			return optional(map[string]any{"MasterLabel": clip(firstNonEmpty(r["masterlabel"], r["developername"]), 80), "DeveloperName": r["developername"], "Priority": json.Number(strconv.Itoa(priority))}, "Description", clip(r["description"], 255))
		}); err != nil {
			return err
		}
	}
	rows, err := u.rows("Territory2")
	if err != nil {
		return err
	}
	parents := map[string]string{} // created target -> source parent
	for _, r := range rows {
		model, ok, err := u.mapped(r["territory2modelid"], "Territory2Model")
		if err != nil {
			return err
		}
		kind, typed, err := u.mapped(r["territory2typeid"], "Territory2Type")
		if err != nil {
			return err
		}
		if !ok || !typed {
			u.counts.code("territory-unmapped")
			continue
		}
		id, err := u.keyed(r, "Territory2", "SELECT id FROM sc_setup.territory2 WHERE tenant_id=$1 AND territory2_model_id=$2 AND lower(developer_name)=lower($3)", []any{model, r["developername"]}, func() map[string]any {
			data := map[string]any{"Name": clip(firstNonEmpty(r["name"], r["developername"]), 80), "DeveloperName": r["developername"], "Territory2ModelId": model, "Territory2TypeId": kind}
			if territoryAccountLevels[r["accountaccesslevel"]] {
				data["AccountAccessLevel"] = r["accountaccesslevel"]
			}
			for column, field := range map[string]string{"opportunityaccesslevel": "OpportunityAccessLevel", "caseaccesslevel": "CaseAccessLevel", "contactaccesslevel": "ContactAccessLevel"} {
				if territoryChildLevels[r[column]] {
					data[field] = r[column]
				}
			}
			return optional(data, "Description", clip(r["description"], 1000))
		})
		if err != nil {
			return err
		}
		if id != "" && r["parentterritory2id"] != "" {
			parents[id] = r["parentterritory2id"]
		}
	}
	for id, parent := range parents {
		target, ok, err := u.mapped(parent, "Territory2")
		if err != nil {
			return err
		}
		if ok {
			if err = u.ops.Update(u.ctx, "Territory2", id, map[string]any{"ParentTerritory2Id": target}); err != nil {
				return err
			}
		}
	}
	return nil
}

// optional adds field to data when value is not empty.
func optional(data map[string]any, field, value string) map[string]any {
	if value != "" {
		data[field] = value
	}
	return data
}
