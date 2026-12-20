package metadata

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/fieldtype"
	"salescompel/internal/recordid"
)

// Plan 81 forecasting catalog: Period, ForecastingType, ForecastingQuota,
// ForecastingAdjustment and the calculated ForecastingItem
// (docs/compat/plan-81-forecasting.md, D81-01). Migration 0039 repeats these
// definitions for existing tenants; TestCatalogSeedParity keeps them in step.

// ForecastRevenueType is the developer name of the one forecast type a
// tenant has: opportunity revenue by close date (D81-02).
const ForecastRevenueType = "OpportunityRevenue"

var (
	// ForecastItemCategories are the single-category rollups in the order
	// the forecast page shows them; ForecastCategoryNames are the
	// Opportunity.ForecastCategoryName value each one sums (D81-04).
	ForecastItemCategories = []string{"PipelineOnly", "BestCaseOnly", "CommitOnly", "ClosedOnly"}
	ForecastCategoryNames  = map[string]string{"PipelineOnly": "Pipeline", "BestCaseOnly": "Best Case", "CommitOnly": "Commit", "ClosedOnly": "Closed"}
	// ForecastAdjustable are the categories a manager can adjust.
	ForecastAdjustable = map[string]bool{"BestCaseOnly": true, "CommitOnly": true}
	forecastObjects    = map[string]bool{"period": true, "forecastingtype": true, "forecastingquota": true, "forecastingadjustment": true, "forecastingitem": true}
)

// IsForecastObject reports whether name is one of the forecasting setup
// objects.
func IsForecastObject(name string) bool { return forecastObjects[strings.ToLower(name)] }

// IsForecastAdjustment reports whether name is ForecastingAdjustment, which
// managers write without a setup permission (D81-07).
func IsForecastAdjustment(name string) bool { return strings.EqualFold(name, "ForecastingAdjustment") }

// forecastSetupObjects returns the Plan 81 setup objects. Their completion
// and Standard/Schema/Queryable flags are applied by SetupObjects.
func forecastSetupObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	ro := func(field, label, column string, k fieldtype.Kind, length int, nillable bool) Field {
		return setupField(field, label, column, k, length, nillable, false)
	}
	money := func(field, label, column string, nillable, edit bool) Field {
		f := setupField(field, label, column, fieldtype.Currency, 0, nillable, edit)
		f.Precision, f.Scale = 18, 2
		return f
	}
	flag := func(field, label, column string, value bool) Field {
		f := ro(field, label, column, fieldtype.Checkbox, 0, false)
		f.DefaultValue = value
		return f
	}
	number := ro("Number", "Number", "number", fieldtype.Number, 0, true)
	number.Type, number.Digits = "int", 9
	periodType := setupPicklist("Type", "Type", "type", []string{"Month", "Quarter", "Year"}, false)
	periodLabel := ro("FullyQualifiedLabel", "Fully Qualified Label", "fully_qualified_label", fieldtype.Text, 255, true)
	periodLabel.NameField = true
	period := []Field{id, periodType,
		ro("StartDate", "Start Date", "start_date", fieldtype.Date, 0, false),
		ro("EndDate", "End Date", "end_date", fieldtype.Date, 0, false),
		number, periodLabel,
		flag("IsForecastPeriod", "Is Forecast Period", "is_forecast_period", false),
	}
	typeLabel := setupField("MasterLabel", "Label", "master_label", fieldtype.Text, 80, false, false)
	typeLabel.NameField, typeLabel.Updateable = true, true
	active := setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, false)
	active.Updateable = true
	roleType := setupPicklist("RoleType", "Role Type", "role_type", []string{"R"}, false)
	dateType := setupPicklist("DateType", "Date Type", "date_type", []string{"OpportunityCloseDate"}, false)
	dateType.Nillable = true
	kind := []Field{id, typeLabel,
		ro("DeveloperName", "Developer Name", "developer_name", fieldtype.Text, 80, false),
		active,
		flag("IsAmount", "Is Amount", "is_amount", false),
		flag("IsQuantity", "Is Quantity", "is_quantity", false),
		roleType, dateType,
		flag("CanDisplayQuotas", "Can Display Quotas", "can_display_quotas", false),
		flag("HasAdjustments", "Has Adjustments", "has_adjustments", false),
		ro("LastActivatedDate", "Last Activated Date", "last_activated_date", fieldtype.DateTime, 0, true),
	}
	typeRef := func(child string) Field {
		return setupLookup("ForecastingTypeId", "Forecasting Type ID", "forecasting_type_id", "ForecastingType", "ForecastingType", child, "Cascade", false, true, false)
	}
	periodRef := func(child string) Field {
		return setupLookup("PeriodId", "Period ID", "period_id", "Period", "Period", child, "Restrict", true, false, false)
	}
	startDate := func(update bool) Field {
		f := setupField("StartDate", "Start Date", "start_date", fieldtype.Date, 0, false, true)
		f.Updateable = update
		return f
	}
	quota := []Field{id,
		setupLookup("QuotaOwnerId", "Quota Owner ID", "quota_owner_id", "User", "QuotaOwner", "ForecastingQuotas", "Cascade", false, true, true),
		typeRef("ForecastingQuotas"), startDate(true), periodRef("ForecastingQuotas"),
		money("QuotaAmount", "Quota Amount", "quota_amount", false, true),
		flag("IsAmount", "Is Amount", "is_amount", true),
		flag("IsQuantity", "Is Quantity", "is_quantity", false),
	}
	itemCategory := func(create bool) Field {
		f := setupPicklist("ForecastingItemCategory", "Forecasting Item Category", "forecasting_item_category", ForecastItemCategories, false)
		f.Createable = create
		return f
	}
	categoryName := setupPicklist("ForecastCategoryName", "Forecast Category", "forecast_category_name", []string{"Pipeline", "Best Case", "Commit", "Closed"}, false)
	categoryName.Nillable = true
	itemRef := setupLookup("ForecastingItemId", "Forecasting Item ID", "forecasting_item_id", "ForecastingItem", "ForecastingItem", "ForecastingAdjustments", "Restrict", true, false, false)
	note := setupField("AdjustmentNote", "Adjustment Note", "adjustment_note", fieldtype.TextArea, 255, true, true)
	adjustment := []Field{id,
		setupLookup("OwnerId", "Owner ID", "owner_id", "User", "Owner", "OwnedForecastingAdjustments", "Cascade", false, false, false),
		setupLookup("ForecastOwnerId", "Forecast Owner ID", "forecast_owner_id", "User", "ForecastOwner", "ForecastingAdjustments", "Cascade", false, true, false),
		typeRef("ForecastingAdjustments"), startDate(false), periodRef("ForecastingAdjustments"),
		itemCategory(true), categoryName, itemRef,
		money("AdjustedAmount", "Adjusted Amount", "adjusted_amount", false, true),
		note,
		flag("IsAmount", "Is Amount", "is_amount", true),
		flag("IsQuantity", "Is Quantity", "is_quantity", false),
	}
	item := []Field{id,
		setupLookup("OwnerId", "Owner ID", "owner_id", "User", "Owner", "ForecastingItems", "Cascade", false, false, false),
		setupLookup("ForecastingTypeId", "Forecasting Type ID", "forecasting_type_id", "ForecastingType", "ForecastingType", "ForecastingItems", "Cascade", false, false, false),
		periodRef("ForecastingItems"),
		itemCategory(false), categoryName,
		money("OwnerOnlyAmount", "Owner Only Amount", "owner_only_amount", true, false),
		money("AmountWithoutAdjustments", "Amount Without Adjustments", "amount_without_adjustments", true, false),
		money("AmountWithoutManagerAdjustment", "Amount Without Manager Adjustment", "amount_without_manager_adjustment", true, false),
		money("ForecastAmount", "Forecast Amount", "forecast_amount", true, false),
		flag("HasAdjustment", "Has Adjustment", "has_adjustment", false),
		flag("IsAmount", "Is Amount", "is_amount", false),
		flag("IsQuantity", "Is Quantity", "is_quantity", false),
	}
	object := func(name, label, plural, table, prefix string, fields []Field, create, update, del bool) Object {
		return Object{Name: name, Label: label, PluralLabel: plural, Table: table, Prefix: prefix, Fields: fields, Createable: create, Updateable: update, Deletable: del}
	}
	return []Object{
		object("Period", "Period", "Periods", "periods", "026", period, false, false, false),
		object("ForecastingType", "Forecasting Type", "Forecasting Types", "forecasting_types", "0Db", kind, false, true, false),
		object("ForecastingQuota", "Forecasting Quota", "Forecasting Quotas", "forecasting_quotas", "0J9", quota, true, true, true),
		object("ForecastingAdjustment", "Forecasting Adjustment", "Forecasting Adjustments", "forecasting_adjustments", "0Ja", adjustment, true, true, true),
		object("ForecastingItem", "Forecasting Item", "Forecasting Items", "forecasting_items", "0Dc", item, false, false, false),
	}
}

// seedForecastTypes gives a new tenant its forecast type, active (D81-02).
func seedForecastTypes(ctx context.Context, tx pgx.Tx, tenant string) error {
	id, e := recordid.New("0Db")
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, "INSERT INTO sc_setup.forecasting_types(id,tenant_id,developer_name,master_label) VALUES($1,$2,$3,'Opportunity Revenue')", id, tenant, ForecastRevenueType)
	return e
}
