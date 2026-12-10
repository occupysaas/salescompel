package records

import (
	"errors"
	"math/big"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// currencyType creates or updates a CurrencyType (S1, D54-07 to D54-09).
// Only Modify All Data may edit currencies; nothing deletes them. The
// corporate currency's rate and status are fixed, and the corporate flag
// can't move (G54-04).
func (w setupWriter) currencyType(op, id string, data map[string]any) (string, error) {
	if !w.p.Perms.System().ModifyAllData {
		return "", errInsufficientAccess
	}
	if v, ok := data["IsoCode"]; ok && op == "create" {
		code, _ := v.(string)
		if !metadata.IsISOCurrency(code) {
			return "", fieldProblem("INVALID_CURRENCY_ISO", "Invalid currency ISO code: "+code, "IsoCode")
		}
		if _, ok := data["DecimalPlaces"]; !ok {
			data["DecimalPlaces"] = metadata.ISODecimals(code)
		}
	}
	if v, ok := data["ConversionRate"]; ok {
		if r, ok := new(big.Rat).SetString(sentDecimal(v)); !ok || r.Sign() <= 0 {
			return "", fieldProblem("INVALID_CURRENCY_CONV_RATE", "The conversion rate must be greater than zero", "ConversionRate")
		}
	}
	if v, ok := data["DecimalPlaces"]; ok {
		if r, ok := new(big.Rat).SetString(sentDecimal(v)); !ok || !r.IsInt() || r.Sign() < 0 || r.Cmp(big.NewRat(6, 1)) > 0 {
			return "", fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Decimal places must be a whole number from 0 to 6", "DecimalPlaces")
		}
	}
	if op == "create" {
		if data["IsCorporate"] == true {
			return "", fieldProblem("INVALID_OPERATION", "The corporate currency can't be changed", "IsCorporate")
		}
		if err := Validate(w.p, metadata.CurrencyTypeObject, data, true); err != nil {
			return "", err
		}
		return insertRecord(w.ctx, w.db, w.p, metadata.CurrencyTypeObject, data, "", map[string]any{"created_by": w.p.User, "modified_by": w.p.User})
	}
	var corporate, active bool
	var code string
	if err := w.db.QueryRow(w.ctx, "SELECT is_corporate,is_active,iso_code FROM sc_setup.currency_types WHERE tenant_id=$1 AND id=$2 FOR UPDATE", w.p.Tenant, id).Scan(&corporate, &active, &code); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", dbError(err)
		}
		return "", dbError(err)
	}
	if v, ok := data["IsCorporate"]; ok && v != corporate {
		return "", fieldProblem("INVALID_OPERATION", "The corporate currency can't be changed", "IsCorporate")
	}
	if corporate {
		if v, ok := data["ConversionRate"]; ok {
			if r, _ := new(big.Rat).SetString(sentDecimal(v)); r == nil || r.Cmp(big.NewRat(1, 1)) != 0 {
				return "", fieldProblem("INVALID_CURRENCY_CORP_RATE", "The corporate currency's conversion rate can't be changed", "ConversionRate")
			}
		}
		if v, ok := data["IsActive"]; ok && v != true {
			return "", fieldProblem("INVALID_OPERATION", "The corporate currency can't be deactivated", "IsActive")
		}
	} else if _, ok := data["IsActive"]; !ok {
		// An update that leaves out IsActive deactivates the currency (S1).
		data["IsActive"] = false
	}
	if err := Validate(w.p, metadata.CurrencyTypeObject, data, false); err != nil {
		return "", err
	}
	if err := updateRecord(w.ctx, w.db, w.p, metadata.CurrencyTypeObject, id, data, map[string]any{"modified_by": w.p.User, "modified_at": "now"}); err != nil {
		return "", err
	}
	if active && data["IsActive"] == false {
		// Users of a deactivated currency move to the corporate one (S9).
		if _, err := w.db.Exec(w.ctx, `UPDATE sc_setup.users SET default_currency_iso_code=(SELECT iso_code FROM sc_setup.currency_types WHERE tenant_id=$1 AND is_corporate)
			WHERE tenant_id=$1 AND default_currency_iso_code=$2`, w.p.Tenant, code); err != nil {
			return "", dbError(err)
		}
	}
	return id, nil
}

// decimalText is v's decimal text, for a number sent as JSON.
func sentDecimal(v any) string {
	switch n := v.(type) {
	case string:
		return n
	case interface{ String() string }:
		return n.String()
	case float64:
		return new(big.Rat).SetFloat64(n).FloatString(10)
	case int:
		return big.NewRat(int64(n), 1).FloatString(0)
	}
	return ""
}
