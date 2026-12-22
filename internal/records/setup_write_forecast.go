package records

import (
	"maps"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// The writes of the forecast objects (Plan 81): the forecast type, quotas
// and manager adjustments. Forecast items and periods are calculated and
// have no writes.

// forecastMonth moves the StartDate in data to the first day of its month,
// as quotas and adjustments are stored (D81-05).
func forecastMonth(data map[string]any) error {
	v, ok := data["StartDate"]
	if !ok || v == nil {
		return nil
	}
	text, _ := v.(string)
	day, err := time.Parse("2006-01-02", text)
	if err != nil {
		return fieldProblem("JSON_PARSER_ERROR", "Expected a date (YYYY-MM-DD)", "StartDate")
	}
	data["StartDate"] = time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	return nil
}

// forecastType fills ForecastingTypeId with the tenant's forecast type when
// a create leaves it out, and refuses another type's ID.
func (w setupWriter) forecastType(data map[string]any) error {
	id, err := w.reference(data, "ForecastingTypeId", "ForecastingType")
	if err != nil || id != "" {
		return err
	}
	if err = w.db.QueryRow(w.ctx, "SELECT id FROM sc_setup.forecasting_types WHERE tenant_id=$1 AND developer_name=$2", w.p.Tenant, metadata.ForecastRevenueType).Scan(&id); err != nil {
		return dbError(err)
	}
	data["ForecastingTypeId"] = id
	return nil
}

// forecastRow reads columns of one forecast row as text, locked for the
// write. A missing row is NOT_FOUND.
func (w setupWriter) forecastRow(table, columns, id string, dest ...any) error {
	return dbError(w.db.QueryRow(w.ctx, "SELECT "+columns+" FROM sc_setup."+table+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", w.p.Tenant, id).Scan(dest...))
}

// forecastLoadID takes the source ID a data load sends with a quota or an
// adjustment, so the row keeps it (D81-09). Outside a load an Id stays in
// the data and is refused as read-only.
func (w setupWriter) forecastLoadID(object string, data map[string]any) (string, map[string]any, error) {
	o, err := w.p.Catalog.Object(object)
	if err != nil {
		return "", nil, err
	}
	data = maps.Clone(data)
	id, err := takeLoadID(w.p, o, data)
	return id, data, err
}

func (w setupWriter) forecastWrite(op, object, id string, data map[string]any) (string, error) {
	keep := ""
	if op == "create" && object == "ForecastingQuota" {
		var err error
		if keep, data, err = w.forecastLoadID(object, data); err != nil {
			return "", err
		}
	}
	if op != "delete" {
		if err := forecastMonth(data); err != nil {
			return "", err
		}
	}
	if object == "ForecastingType" {
		// The one type can be renamed and switched off and on (D81-02).
		if op != "update" {
			return "", errInsufficientAccess
		}
		if err := Validate(w.p, object, data, false); err != nil {
			return "", err
		}
		var extra map[string]any
		if on, _ := data["IsActive"].(bool); on {
			var was bool
			if err := w.forecastRow("forecasting_types", "is_active", id, &was); err != nil {
				return "", err
			}
			if !was {
				extra = map[string]any{"last_activated_date": time.Now().UTC()}
			}
		}
		return id, updateRecord(w.ctx, w.db, w.p, maskSetupWrite, object, id, data, extra)
	}
	if op == "delete" {
		return id, removeRecord(w.ctx, w.db, w.p, object, id)
	}
	owner, kind, month := "", "", ""
	if op == "update" {
		if err := w.forecastRow("forecasting_quotas", "quota_owner_id,forecasting_type_id,start_date::text", id, &owner, &kind, &month); err != nil {
			return "", err
		}
	} else {
		if v, ok := data["QuotaOwnerId"]; !ok || v == nil || v == "" {
			data["QuotaOwnerId"] = w.p.User // defaulted on create
		}
		if err := w.forecastType(data); err != nil {
			return "", err
		}
	}
	if err := Validate(w.p, object, data, op == "create"); err != nil {
		return "", err
	}
	if next, err := w.reference(data, "QuotaOwnerId", "User"); err != nil {
		return "", err
	} else if next != "" {
		owner = next
	}
	if v, ok := data["ForecastingTypeId"].(string); ok && op == "create" {
		kind = v
	}
	if v, ok := data["StartDate"].(string); ok {
		month = v
	}
	if err := w.duplicate("SELECT id FROM sc_setup.forecasting_quotas WHERE tenant_id=$1 AND quota_owner_id=$2 AND forecasting_type_id=$3 AND start_date=$4::date AND id<>$5", owner, kind, month, id); err != nil {
		return "", err
	}
	if op == "create" {
		return insertRecord(w.ctx, w.db, w.p, maskSetupWrite, object, data, keep, nil)
	}
	return id, updateRecord(w.ctx, w.db, w.p, maskSetupWrite, object, id, data, nil)
}

// forecastAdmin reports whether the caller writes every adjustment.
func forecastAdmin(p Principal) bool { return p.Perms.System().ModifyAllData }

// forecastBelow reports whether user is in a role below the caller's.
func (w setupWriter) forecastBelow(user string) (bool, error) {
	var below bool
	err := w.db.QueryRow(w.ctx, "SELECT EXISTS(SELECT FROM sc_sharing.user_principals WHERE tenant_id=$1 AND user_id=$2 AND principal_id=$3 AND principal_id<>user_id)", w.p.Tenant, w.p.User, user).Scan(&below)
	return below, dbError(err)
}

// forecastAdjustmentWrite creates, changes or deletes a manager adjustment
// (D81-06, D81-08). A user adjusts the forecast of someone in a role below
// theirs; the adjustment then belongs to that user, who alone (with Modify
// All Data) changes or deletes it. An adjustment the caller can't read is
// not found.
func forecastAdjustmentWrite(w setupWriter, op, id string, data map[string]any) (string, error) {
	const object = "ForecastingAdjustment"
	var err error
	// As for reading them: the numbers are sums of opportunity amounts.
	if !forecastAdmin(w.p) && !soql.ForecastReadable(w.p) {
		return "", errInsufficientAccess
	}
	if op != "create" {
		if id, err = normalizeID(w.p, object, id); err != nil {
			return "", dbError(pgx.ErrNoRows)
		}
	}
	if data, err = canonicalFields(w.p, object, data); err != nil {
		return "", err
	}
	// A data load keeps the source's ID and the manager who made the
	// adjustment (D81-09).
	keep, maker := "", w.p.User
	if op == "create" && w.p.Load {
		if keep, data, err = w.forecastLoadID(object, data); err != nil {
			return "", err
		}
		if loaded, lerr := w.reference(data, "OwnerId", "User"); lerr != nil {
			return "", lerr
		} else if loaded != "" {
			maker = loaded
		}
		delete(data, "OwnerId")
	}
	// Whose forecast an adjustment is of, and who made it, never change:
	// the owner is the caller, and an update takes the amount and the note.
	for field := range data {
		if op == "create" && field != "OwnerId" || field == "AdjustedAmount" || field == "AdjustmentNote" {
			continue
		}
		return "", fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: "+field+". Please check the security settings of this field and verify that it is read/write for your profile or permission set.", field)
	}
	if op != "create" {
		var owner, subject string
		if err = w.forecastRow("forecasting_adjustments", "owner_id,forecast_owner_id", id, &owner, &subject); err != nil {
			return "", err
		}
		if !forecastAdmin(w.p) && owner != w.p.User {
			if below, berr := w.forecastBelow(owner); berr != nil {
				return "", berr
			} else if !below {
				return "", dbError(pgx.ErrNoRows)
			}
			return "", errInsufficientAccess
		}
		if op == "delete" {
			return id, removeRecord(w.ctx, w.db, w.p, object, id)
		}
		if err = Validate(w.p, object, data, false); err != nil {
			return "", err
		}
		return id, updateRecord(w.ctx, w.db, w.p, maskSetupWrite, object, id, data, nil)
	}
	if err = forecastMonth(data); err != nil {
		return "", err
	}
	if err = w.forecastType(data); err != nil {
		return "", err
	}
	if err = Validate(w.p, object, data, true); err != nil {
		return "", err
	}
	subject, err := w.reference(data, "ForecastOwnerId", "User")
	if err != nil {
		return "", err
	}
	if !forecastAdmin(w.p) {
		if below, berr := w.forecastBelow(subject); berr != nil {
			return "", berr
		} else if !below {
			return "", fieldProblem("INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY", "You can adjust the forecasts of the users in the roles below yours.", "ForecastOwnerId")
		}
	}
	category, _ := data["ForecastingItemCategory"].(string)
	if !metadata.ForecastAdjustable[category] {
		return "", fieldProblem(integrityCode, "Only the Best Case and Commit forecasts can be adjusted.", "ForecastingItemCategory")
	}
	if err = w.duplicate("SELECT id FROM sc_setup.forecasting_adjustments WHERE tenant_id=$1 AND forecast_owner_id=$2 AND forecasting_type_id=$3 AND start_date=$4::date AND forecasting_item_category=$5 AND owner_id=$6",
		subject, data["ForecastingTypeId"], data["StartDate"], category, maker); err != nil {
		return "", err
	}
	return insertRecord(w.ctx, w.db, w.p, maskSetupWrite, object, data, keep, map[string]any{"owner_id": maker})
}
