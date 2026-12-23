package platform

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/cutover"
	"salescompel/internal/extract"
)

// A SalesCompel tenant stands in for the source org.
func TestRehearsalEndToEnd(t *testing.T) {
	src := newWriteFixture(t)
	s := src.s
	setTestBlobStore(t, s)
	ctx := t.Context()
	if _, err := s.pool.Exec(ctx, "UPDATE sc_catalog.settings SET created_at=now()-interval '2 days' WHERE tenant_id=$1", src.tenant); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(src.h)
	defer server.Close()
	c, err := extract.NewClient(server.URL, src.token, "65.0", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	only := []string{"Account", "Contact"}
	run := func(ctx context.Context, out string, delta *extract.Delta) error {
		_, err := extract.Run(ctx, c, extract.Options{Out: out, Objects: only, NoMetadata: true, Delta: delta})
		return err
	}
	tenant, _ := rehearsalTenant(t, s)
	steps := s.RehearsalSteps(RehearsalOptions{Tenant: tenant, AcceptBlockers: true})
	steps.Extract = func(ctx context.Context, out string) error { return run(ctx, out, nil) }
	steps.DeltaExtract = func(ctx context.Context, base, out string) error {
		time.Sleep(1100 * time.Millisecond) // the base must be the older bundle
		w := bodyValidationRequest(t, src.h, "POST", apiBase+"sobjects/Account", `{"Name":"Added"}`, src.token)
		if w.Code != 201 {
			t.Errorf("create: %d %s", w.Code, w.Body)
		}
		d, err := extract.DeltaFrom(base)
		if err != nil {
			return err
		}
		return run(ctx, out, d)
	}
	out := filepath.Join(t.TempDir(), "rehearsal")
	r, err := cutover.Rehearse(ctx, steps, cutover.Options{Tenant: tenant, Out: out, Now: time.Now, AcceptBlockers: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range r.Steps {
		if st.State != cutover.Done {
			t.Errorf("%s: %s %s", st.Name, st.State, st.Error)
		}
	}
	// Without the ends of the phases, Account would get the time of
	// everything before it.
	for _, phase := range []string{"dry-run", "users"} {
		if !slices.ContainsFunc(r.Steps[2].Objects, func(o cutover.ObjectTime) bool { return o.Phase == phase && o.Object == "" }) {
			t.Errorf("no time for %s in %v", phase, r.Steps[2].Objects)
		}
	}
	if r.Unexplained != 0 || !r.Window.Complete || !r.Window.ShortDelta || r.Window.DeltaSpanSeconds <= 0 {
		t.Errorf("%+v", r)
	}
	var added int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND name='Added'", tenant).Scan(&added); err != nil || added != 1 {
		t.Errorf("the delta's account: %d %v", added, err)
	}

	t.Run("later loads warn", func(t *testing.T) {
		var b strings.Builder
		if err := s.WarnRehearsal(ctx, tenant, &b); err != nil || !strings.Contains(b.String(), "cutover cleanup") {
			t.Fatalf("%q %v", b.String(), err)
		}
		b.Reset()
		if err := s.WarnRehearsal(ctx, src.tenant, &b); err != nil || b.Len() != 0 {
			t.Fatalf("%q %v", b.String(), err)
		}
	})
	t.Run("cleanup", func(t *testing.T) {
		if err := s.DeleteRehearsalTenant(ctx, tenant); err != nil {
			t.Fatal(err)
		}
		if left := tenantRows(t, s, tenant); len(left) != 0 {
			t.Fatal(left)
		}
	})
}

func TestCreateRehearsalTenantBadName(t *testing.T) {
	s := testStore(t)
	for _, name := range []string{"", "two words", strings.Repeat("x", 80)} {
		if _, err := s.CreateRehearsalTenant(t.Context(), name); err == nil || !strings.Contains(err.Error(), "tenant name") {
			t.Errorf("%q: %v", name, err)
		}
	}
}
