package platform

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
)

// operatorStore signs in as the documented operator: a login that is a member
// of salescompel_owner and no superuser, so row security applies to it.
func operatorStore(t *testing.T, s *Store) *Store {
	t.Helper()
	ctx := t.Context()
	name := "load_operator_" + rand.Text()
	role := pgx.Identifier{name}.Sanitize()
	if _, err := s.pool.Exec(ctx, "CREATE ROLE "+role+" LOGIN PASSWORD '"+name+"'; GRANT salescompel_owner TO "+role); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := s.pool.Exec(context.Background(), "DROP OWNED BY "+role+"; DROP ROLE "+role); err != nil {
			t.Errorf("drop the test operator: %v", err)
		}
	})
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, name)
	o, err := OpenOperator(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(o.Close)
	return o
}

// The other load tests connect as a superuser, whom row security skips.
func TestLoadMetadataAsOperator(t *testing.T) {
	s := testStore(t)
	setTestBlobStore(t, s)
	o := operatorStore(t, s)
	setTestBlobStore(t, o)
	tenant, _ := rehearsalTenant(t, o)
	export, meta := rehearsalInput(t)
	r, err := o.Load(t.Context(), LoadOptions{Tenant: tenant, Inputs: []string{export}, Metadata: meta, AcceptBlockers: true, Out: filepath.Join(t.TempDir(), "load")})
	if err != nil {
		t.Fatalf("exit %d: %v", r.Exit, err)
	}
	if err := o.DeleteRehearsalTenant(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
}
