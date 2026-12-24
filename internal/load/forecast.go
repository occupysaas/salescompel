package load

// Plan 81 (D81-09): a source forecast type maps to the tenant's type with
// the same DeveloperName; quotas and manager adjustments then load as
// records through the ID map. Forecast items and periods are calculated in
// SalesCompel and are not loaded.
func init() {
	naturalKeyObjects = append(naturalKeyObjects, "ForecastingType")
	skipObjects = append(skipObjects, "ForecastingItem", "Period")
}

// forecastTypes maps the forecast types of the input. A type SalesCompel
// doesn't have (quantity, splits, territories, product families) stays
// unmapped, so its quotas and adjustments fail as rows with an unresolved
// reference; the warning says why.
func (u *userPhase) forecastTypes() error {
	rows, err := u.rows("ForecastingType")
	for _, r := range rows {
		if known, kerr := u.known(r["id"]); kerr != nil {
			return kerr
		} else if known {
			continue
		}
		ok, merr := u.match(r["id"], "ForecastingType", "SELECT id FROM sc_setup.forecasting_types WHERE tenant_id=$1 AND lower(developer_name)=lower($2)", r["developername"])
		if merr != nil {
			return merr
		}
		if !ok {
			u.counts.code("forecast-type-unmapped")
		}
	}
	return err
}
