package gate

import (
	"errors"
	"testing"
)

// An administrator of a rehearsal tenant can't switch its mail on (Plan 85).
func TestGateBlocksRehearsal(t *testing.T) {
	const tenant = "gate-rehearsal"
	tx := begin(t, tenant)
	exec(t, tx, "INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES($1,'all','00000000c185')", tenant)
	for _, class := range []Class{User, System} {
		if err := Check(t.Context(), tx, tenant, class); err != nil {
			t.Fatalf("ordinary tenant, class %d: %v", class, err)
		}
	}
	exec(t, tx, "RESET ROLE")
	exec(t, tx, "UPDATE public.tenants SET rehearsal=true WHERE id=$1", tenant)
	exec(t, tx, "SET LOCAL ROLE salescompel_records")
	for _, class := range []Class{User, System} {
		if err := Check(t.Context(), tx, tenant, class); !errors.Is(err, ErrBlocked) {
			t.Fatalf("rehearsal, class %d: %v", class, err)
		}
	}
}
