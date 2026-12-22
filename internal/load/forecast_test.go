package load

import "testing"

// Plan 81 (D81-09): a forecast type maps by DeveloperName; quotas and
// manager adjustments load as records and keep who made them; items and
// periods are calculated and not loaded; another type's rows are not loaded.
func TestLoadForecasts(t *testing.T) {
	tt := newTestTenant(t)
	revenue, quantity := sfID("0Db000000000Fr1"), sfID("0Db000000000Fq1")
	manager, rep := sfID("005000000000Fm1"), sfID("005000000000Fr1")
	quota, other, adjustment := sfID("0J9000000000Fq1"), sfID("0J9000000000Fq2"), sfID("0Ja000000000Fa1")
	in, _ := writeCSVs(t, map[string]string{
		"ForecastingType.csv": "Id,DeveloperName,MasterLabel,IsActive,IsAmount\n" + revenue + ",OpportunityRevenue,Opportunity Revenue,true,true\n" + quantity + ",OpportunityQuantity,Opportunity Quantity,true,false\n",
		"User.csv": userHeader + userRow(manager, tt.tenant+".f81m@example.invalid", tt.tenant+".f81m@example.invalid", "") +
			userRow(rep, tt.tenant+".f81r@example.invalid", tt.tenant+".f81r@example.invalid", ""),
		"ForecastingQuota.csv": "Id,QuotaOwnerId,ForecastingTypeId,StartDate,QuotaAmount,PeriodId,IsAmount,IsQuantity\n" +
			quota + "," + rep + "," + revenue + ",2031-03-01,300.00," + sfID("0260000000003F1") + ",true,false\n" +
			other + "," + rep + "," + quantity + ",2031-03-01,5.00," + sfID("0260000000003F1") + ",false,true\n",
		"ForecastingAdjustment.csv": "Id,OwnerId,ForecastOwnerId,ForecastingTypeId,StartDate,ForecastingItemCategory,ForecastCategoryName,AdjustedAmount,AdjustmentNote,ForecastingItemId,PeriodId,IsAmount\n" +
			adjustment + "," + manager + "," + rep + "," + revenue + ",2031-03-01,CommitOnly,Commit,500.00,From the source," + sfID("0Dc000000000Fi1") + "," + sfID("0260000000003F1") + ",true\n",
		"ForecastingItem.csv": "Id,OwnerId,ForecastAmount\n" + sfID("0Dc000000000Fi1") + "," + rep + ",500.00\n",
		"Period.csv":          "Id,Type,StartDate,EndDate\n" + sfID("0260000000003F1") + ",Month,2031-03-01,2031-03-31\n",
	})
	l := tt.loader(in, "h", Options{UsersFile: tt.usersFile("SourceUserId,Target\n" + manager + ",create\n" + rep + ",create\n")})
	tt.loadAll(l)

	target, object := tt.mapped(l, revenue)
	if object != "ForecastingType" || tt.count("SELECT count(*) FROM sc_setup.forecasting_types WHERE tenant_id=$1 AND id=$2 AND developer_name='OpportunityRevenue'", target) != 1 {
		t.Fatalf("forecast type mapped to %s %s", target, object)
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.forecasting_types WHERE tenant_id=$1"); n != 1 {
		t.Fatalf("forecast types %d", n)
	}
	owner, _ := tt.mapped(l, rep)
	maker, _ := tt.mapped(l, manager)
	if n := tt.count("SELECT count(*) FROM sc_setup.forecasting_quotas WHERE tenant_id=$1 AND quota_owner_id=$2 AND forecasting_type_id=$3 AND start_date='2031-03-01' AND quota_amount=300", owner, target); n != 1 {
		o, c, fl := tt.outcome(l, "ForecastingQuota", 1)
		t.Fatalf("quotas %d (%s %s %s; %+v)", n, o, c, fl, tt.stepCounts(l, "ForecastingQuota"))
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.forecasting_quotas WHERE tenant_id=$1"); n != 1 {
		t.Fatalf("the quantity type's quota was loaded: %d quotas", n)
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.forecasting_adjustments WHERE tenant_id=$1 AND owner_id=$2 AND forecast_owner_id=$3 AND adjusted_amount=500 AND adjustment_note='From the source' AND forecasting_item_category='CommitOnly'", maker, owner); n != 1 {
		o, c, fl := tt.outcome(l, "ForecastingAdjustment", 1)
		t.Fatalf("adjustments %d (%s %s %s; %+v)", n, o, c, fl, tt.stepCounts(l, "ForecastingAdjustment"))
	}
	if c := tt.userCounts(l); c.Codes["forecast-type-unmapped"] != 1 {
		t.Fatalf("counts %+v", c)
	}
}
