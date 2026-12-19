package migration

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestForecastingItemsView checks the arithmetic of sc_setup.forecasting_items
// (Plan 81, D81-03 to D81-06) on rows written directly: a top user above a
// boss above two reps, opportunities in two currencies, and adjustments at
// two levels.
func TestForecastingItemsView(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	seedTenant(t, p, "f81")
	const top, boss, rep1, rep2 = "005000000000001AAA", "005000000000002AAA", "005000000000003AAA", "005000000000004AAA"
	exec := func(tx pgx.Tx, sql string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	items := func(tx pgx.Tx, period string) string {
		t.Helper()
		var out string
		if e := tx.QueryRow(ctx, `SELECT coalesce(string_agg(substr(owner_id,13,4)||' '||forecasting_item_category||' '||owner_only_amount||'/'||amount_without_adjustments||'/'||amount_without_manager_adjustment||'/'||forecast_amount||CASE WHEN has_adjustment THEN '*' ELSE '' END,'; '
			ORDER BY owner_id,forecasting_item_category),'') FROM sc_setup.forecasting_items WHERE period_id=$1`, period).Scan(&out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	if e := inTenant(p, "f81", func(tx pgx.Tx) error {
		for i, id := range []string{top, boss, rep1, rep2} {
			exec(tx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,'f81',$2,$2,'unused','admin')", id, fmt.Sprintf("f81-%d@example.invalid", i))
			exec(tx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
				SELECT $1,'f81',$2,$2,'U','u','u@example.invalid',id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id='f81' ORDER BY name LIMIT 1`, id, fmt.Sprintf("f81-%d@example.invalid", i))
		}
		// The closure Plan 34 keeps: each user, and everyone in a role below.
		for user, below := range map[string][]string{top: {top, boss, rep1, rep2}, boss: {boss, rep1, rep2}, rep1: {rep1}, rep2: {rep2}} {
			for _, principal := range below {
				exec(tx, "INSERT INTO sc_sharing.user_principals(tenant_id,user_id,principal_id) VALUES('f81',$1,$2)", user, principal)
			}
		}
		exec(tx, "UPDATE sc_catalog.settings SET multi_currency=true WHERE tenant_id='f81'")
		exec(tx, "INSERT INTO sc_setup.currency_types(id,tenant_id,iso_code,conversion_rate,decimal_places,is_active,is_corporate) VALUES('01L000000000001AAA','f81','USD',1,2,true,true),('01L000000000002AAA','f81','EUR',0.5,2,true,false)")
		for i, o := range [][5]string{
			{rep1, "100", "2031-03-10", "Pipeline", ""}, {rep1, "200", "2031-03-31", "Commit", "USD"}, {rep2, "25", "2031-03-01", "Commit", "EUR"},
			{boss, "1000", "2031-03-15", "Commit", ""}, {rep1, "70", "2031-04-01", "Closed", ""}, {rep1, "999", "2031-03-05", "Omitted", ""},
		} {
			exec(tx, "INSERT INTO public.opportunities(tenant_id,id,name,stage_name,close_date,owner_id,amount,forecast_category_name,currency_iso_code) VALUES('f81',$1,'Deal','Qualify',$2::date,$3,$4::numeric,$5,nullif($6,''))",
				fmt.Sprintf("0060000000000%02dAAA", i), o[2], o[0], o[1], o[3], o[4])
		}
		const march, april = "026000000203103AAA", "026000000203104AAA"
		// rep2's 25 EUR is 50 in the corporate currency.
		if got, want := items(tx, march), "001A CommitOnly 0.00/1250.00/1250.00/1250.00; 001A PipelineOnly 0.00/100.00/100.00/100.00; 002A CommitOnly 1000.00/1250.00/1250.00/1250.00; 002A PipelineOnly 0.00/100.00/100.00/100.00; "+
			"003A CommitOnly 200.00/200.00/200.00/200.00; 003A PipelineOnly 100.00/100.00/100.00/100.00; 004A CommitOnly 50.00/50.00/50.00/50.00"; got != want {
			t.Fatalf("items\n got %s\nwant %s", got, want)
		}
		if got := items(tx, april); got != "001A ClosedOnly 0.00/70.00/70.00/70.00; 002A ClosedOnly 0.00/70.00/70.00/70.00; 003A ClosedOnly 70.00/70.00/70.00/70.00" {
			t.Fatalf("april %s", got)
		}
		var kind string
		if e := tx.QueryRow(ctx, "SELECT id FROM sc_setup.forecasting_types WHERE tenant_id='f81'").Scan(&kind); e != nil {
			t.Fatal(e)
		}
		adjust := func(id, owner, subject, month, category, amount string) {
			exec(tx, "INSERT INTO sc_setup.forecasting_adjustments(id,tenant_id,owner_id,forecast_owner_id,forecasting_type_id,start_date,forecasting_item_category,adjusted_amount) VALUES($1,'f81',$2,$3,$4,$5::date,$6,$7::numeric)", id, owner, subject, kind, month, category, amount)
		}
		// The boss adjusts rep1: everyone above sees 300 more.
		adjust("0Ja000000000001AAA", boss, rep1, "2031-03-01", "CommitOnly", "500")
		if got, want := items(tx, march), "001A CommitOnly 0.00/1250.00/1550.00/1550.00; 001A PipelineOnly 0.00/100.00/100.00/100.00; 002A CommitOnly 1000.00/1250.00/1550.00/1550.00; 002A PipelineOnly 0.00/100.00/100.00/100.00; "+
			"003A CommitOnly 200.00/200.00/200.00/500.00*; 003A PipelineOnly 100.00/100.00/100.00/100.00; 004A CommitOnly 50.00/50.00/50.00/50.00"; got != want {
			t.Fatalf("after the boss's adjustment\n got %s\nwant %s", got, want)
		}
		// The top adjusts the boss: it replaces everything below, rep1's adjustment included.
		adjust("0Ja000000000002AAA", top, boss, "2031-03-01", "CommitOnly", "2000")
		if got, want := items(tx, march), "001A CommitOnly 0.00/1250.00/2000.00/2000.00; 001A PipelineOnly 0.00/100.00/100.00/100.00; 002A CommitOnly 1000.00/1250.00/1550.00/2000.00*; 002A PipelineOnly 0.00/100.00/100.00/100.00; "+
			"003A CommitOnly 200.00/200.00/200.00/500.00*; 003A PipelineOnly 100.00/100.00/100.00/100.00; 004A CommitOnly 50.00/50.00/50.00/50.00"; got != want {
			t.Fatalf("after the top's adjustment\n got %s\nwant %s", got, want)
		}
		// An adjustment where no opportunity is: the item appears, and so do those above.
		adjust("0Ja000000000003AAA", boss, rep2, "2031-05-01", "BestCaseOnly", "40")
		if got := items(tx, "026000000203105AAA"); got != "001A BestCaseOnly 0.00/0.00/40.00/40.00; 002A BestCaseOnly 0.00/0.00/40.00/40.00; 004A BestCaseOnly 0.00/0.00/0.00/40.00*" {
			t.Fatalf("may %s", got)
		}
		// The stored item ID of an adjustment is the item's.
		var linked int
		if e := tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup.forecasting_adjustments a JOIN sc_setup.forecasting_items i ON i.tenant_id=a.tenant_id AND i.id=a.forecasting_item_id AND i.owner_id=a.forecast_owner_id AND i.period_id=a.period_id WHERE a.tenant_id='f81'").Scan(&linked); e != nil || linked != 3 {
			t.Fatalf("adjustments linked to their items: %d %v", linked, e)
		}
		var periods int
		if e := tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup.periods WHERE tenant_id='f81' AND (id,type,start_date,end_date) IN (('026000000203102AAA','Month','2031-02-01','2031-02-28'),('026000000q20314AAA','Quarter','2031-10-01','2031-12-31'),('0260000000y2031AAA','Year','2031-01-01','2031-12-31'))").Scan(&periods); e != nil || periods != 3 {
			t.Fatalf("periods %d %v", periods, e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
