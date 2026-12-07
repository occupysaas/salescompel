package platform

import (
	"context"
	"os"
	"sort"
	"testing"
	"time"

	"salescompel/internal/reports"
)

// spec: rpt-09
func TestReportPerformance(t *testing.T) {
	if raceEnabled {
		t.Skip("report performance timings exclude the race detector; measured by the dedicated non-race database gate invocation")
	}
	if os.Getenv("TIMING_TESTS") != "1" {
		t.Skip("set TIMING_TESTS=1 for 50,000-record report performance check")
	}
	f, viewer := reportPerformanceFixture(t)
	d := pipelineReport()
	d.Groupings = append(d.Groupings, reports.Grouping{Path: "CloseDate", Order: "ASC", DateGranularity: "Month"})
	d.Measures = append(d.Measures, reports.Measure{Function: "AVG", Path: "Amount"})
	d.ShowDetails = true
	durations := make([]time.Duration, 20)
	for i := range durations {
		start := time.Now()
		r, e := runReport(t, f, viewer, d, reports.RunOptions{})
		durations[i] = time.Since(start)
		if e != nil {
			t.Fatal(e)
		}
		n := 0
		for _, g := range r.Groups {
			for _, child := range g.Groups {
				n += len(child.Rows)
			}
		}
		if r.Total.Count != 50000 || n != 2000 || !r.Truncated {
			t.Fatalf("count=%d details=%d truncated=%t", r.Total.Count, n, r.Truncated)
		}
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p95 := durations[18]
	t.Logf("p95=%s (20 report runs, 50,000 Opportunities, Standard User, Private default, hierarchy and sharing rule)", p95)
	if p95 >= time.Second {
		t.Errorf("p95 %s must be < 1s", p95)
	}
}

func reportPerformanceFixture(t *testing.T) (writeFixture, string) {
	t.Helper()
	f := newWriteFixture(t)
	_, viewer, rep, _ := hierarchy(t, f)
	peer := sharingUser(t, f, "report-rule-owner", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	source := f.created("Group", `{"Name":"Report sellers","DeveloperName":"ReportSellers"}`)
	target := f.created("Group", `{"Name":"Report viewers","DeveloperName":"ReportViewers"}`)
	f.created("GroupMember", `{"GroupId":"`+source+`","UserOrGroupId":"`+peer+`"}`)
	f.created("GroupMember", `{"GroupId":"`+target+`","UserOrGroupId":"`+viewer+`"}`)
	ctx := context.Background()
	if _, e := f.s.AddSharingRule(ctx, f.tenant, SharingRule{Object: "Opportunity", Name: "Report sharing", Source: source, Target: target, Access: "Read"}); e != nil {
		t.Fatal(e)
	}
	e := as(t, f, f.user, func(s *Store, p Principal) error {
		_, e := s.tx.Exec(ctx, `INSERT INTO opportunities(tenant_id,id,name,owner_id,stage_name,close_date,amount)
 SELECT $1,'006'||lpad(n::text,12,'0')||'AAA','Report '||n,CASE WHEN n<=20000 THEN $2 WHEN n<=30000 THEN $4 ELSE $3 END,
 CASE n%3 WHEN 0 THEN 'Qualify' WHEN 1 THEN 'Propose' ELSE 'Closed Won' END,
 '2026-01-01'::date+(n%365)::int,(n%10000)::numeric/10 FROM generate_series(1,50000) n`, p.Tenant, viewer, peer, rep)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.pool.Exec(ctx, "ANALYZE public.opportunities"); e != nil {
		t.Fatal(e)
	}
	runtime, e := OpenRuntime(ctx, StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(runtime.Close)
	f.s = runtime

	return f, viewer
}
