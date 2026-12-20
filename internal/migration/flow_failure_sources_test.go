package migration

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// flowDeleteSourceAt is the index of migration 40 in the manifest.
func flowDeleteSourceAt(t *testing.T) int {
	t.Helper()
	at := slices.IndexFunc(manifest(), func(c change) bool { return c.entry.Version == 40 })
	if at < 0 {
		t.Fatal("migration 40 is missing")
	}
	return at
}

// logFailure stores one failed interview with this source.
func logFailure(t *testing.T, p *pgxpool.Pool, source string) error {
	t.Helper()
	_, err := p.Exec(t.Context(), `INSERT INTO sc_flow.interview_failures(tenant_id,id,definition_id,version_id,version_number,flow_name,element,element_kind,code,message,source,run_as,interview_guid,failed_at)
 VALUES('sources',$1,'def','ver',1,'Example','S1','screens','ERROR','message',$2,'user','guid',now())`, source, source)
	return err
}

// wantFailureSources checks every source the failure log's API lists
// (api/candidate-openapi.yaml) and refuses another one.
func wantFailureSources(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	productExec(t, p, "DELETE FROM sc_flow.interview_failures")
	for _, source := range []string{"api", "before-save", "after-save", "before-delete", "scheduled-path", "schedule", "screen", "email-delivery"} {
		if err := logFailure(t, p, source); err != nil {
			t.Errorf("%s: %v", source, err)
		}
	}
	wantSourceRefused(t, p, "other")
}

func wantSourceRefused(t *testing.T, p *pgxpool.Pool, source string) {
	t.Helper()
	if err := logFailure(t, p, source); err == nil || !strings.Contains(err.Error(), "interview_failures_source_check") {
		t.Errorf("%s: %v, want the source constraint's refusal", source, err)
	}
}

func failureTenant(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	productExec(t, p, "INSERT INTO tenants(id) VALUES('sources')")
	productExec(t, p, "INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES('sources','def','Example')")
}

// A database that logged a failed screen flow before migration 40 upgrades
// and keeps the row.
func TestFlowFailureSourcesUpgrade(t *testing.T) {
	p := testPool(t)
	if err := up(t.Context(), p, manifest()[:flowDeleteSourceAt(t)]); err != nil {
		t.Fatal(err)
	}
	failureTenant(t, p)
	if err := logFailure(t, p, "screen"); err != nil {
		t.Fatal(err)
	}
	if err := Up(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := p.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.interview_failures WHERE source='screen'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("screen failures = %d, %v", n, err)
	}
	wantFailureSources(t, p)
}

// A database that applied migration 40 as first merged, without "screen",
// still passes the history check and gets the value back.
func TestFlowFailureSourcesRepaired(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:flowDeleteSourceAt(t)+1]); err != nil {
		t.Fatal(err)
	}
	failureTenant(t, p)
	// The file as first merged: today's without "screen". Its hash has to be
	// the one the history check still accepts.
	current, err := sources.ReadFile("migrations/0040_flow_delete_source.sql")
	if err != nil {
		t.Fatal(err)
	}
	merged := strings.Replace(string(current), ",'screen'", "", 1)
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(merged)))
	if !slices.Equal(historicalChecksums[40], []string{sum}) {
		t.Fatalf("accepted checksums for 40 = %v, want %s", historicalChecksums[40], sum)
	}
	productExec(t, p, merged)
	productExec(t, p, fmt.Sprintf("UPDATE sc_control.schema_migrations SET checksum='%s' WHERE version=40", sum))
	wantSourceRefused(t, p, "screen")
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	wantFailureSources(t, p)
}
