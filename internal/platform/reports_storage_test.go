package platform

import (
	"context"
	"testing"
)

// spec: fld-03
func TestReportsDashboardsRuntimePrivileges(t *testing.T) {
	owner := testStore(t)
	ctx := context.Background()
	urls := limitedURLs(t)
	config := StoreConfig{urls[0], urls[1]}
	runtime, e := OpenRuntime(ctx, config)
	if e != nil {
		t.Fatalf("report storage must allow safe runtime startup: %v", e)
	}
	runtime.Close()
	for _, table := range []string{"reports", "dashboards", "dashboard_reports", "report_objects"} {
		t.Run(table, func(t *testing.T) {
			if _, e := owner.pool.Exec(ctx, "ALTER TABLE sc_ui."+table+" NO FORCE ROW LEVEL SECURITY"); e != nil {
				t.Fatal(e)
			}
			runtime, e := OpenRuntime(ctx, config)
			_, restoreErr := owner.pool.Exec(ctx, "ALTER TABLE sc_ui."+table+" FORCE ROW LEVEL SECURITY")
			if restoreErr != nil {
				t.Fatal(restoreErr)
			}
			if e == nil {
				runtime.Close()
				t.Fatal("accepted report storage without forced RLS")
			}
		})
	}
}
