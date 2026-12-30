package flow

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestActivateRefused(t *testing.T) {
	tx, ctx := ownerTx(t), t.Context()
	recordCatalog(t, tx)
	if _, _, err := AddVersion(ctx, tx, "Watch", fixture(t), "005u1"); err != nil {
		t.Fatal(err)
	}
	r, err := Activate(ctx, tx, "Watch", 1)
	if err != nil || r.Supported || len(r.Reasons) != 5 {
		t.Fatalf("report %+v, err %v", r, err)
	}
	// The declared <status>Active</status> does not make it active either.
	if d, _ := mustGet(t, tx, "Watch"); d.ActiveVersion != nil {
		t.Fatalf("active_version %d", *d.ActiveVersion)
	}
	if _, err = Activate(ctx, tx, "Watch", 2); !errors.Is(err, ErrNoSuchVersion) {
		t.Fatalf("missing version: %v", err)
	}
	if _, err = Activate(ctx, tx, "Nobody", 1); !errors.Is(err, ErrNoSuchFlow) {
		t.Fatalf("missing flow: %v", err)
	}
	if err = Deactivate(ctx, tx, "Nobody"); !errors.Is(err, ErrNoSuchFlow) {
		t.Fatalf("deactivate a missing flow: %v", err)
	}
}

// UserMode is stored as deployed, and the flow stays inactive.
func TestActivateUserModeRefused(t *testing.T) {
	registerForTest(t, "start", "recordUpdates")
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	tx, ctx := ownerTx(t), t.Context()
	body := []byte("<Flow><processType>AutoLaunchedFlow</processType><runInMode>UserMode</runInMode><start/></Flow>")
	if _, _, err := AddVersion(ctx, tx, "Strict", body, "005u1"); err != nil {
		t.Fatal(err)
	}
	r, err := Activate(ctx, tx, "Strict", 1)
	if err != nil || r.Supported || !slices.ContainsFunc(r.Reasons, func(x Reason) bool { return x.Element == "runInMode" }) {
		t.Fatalf("report %+v, err %v", r, err)
	}
	if d, vs := mustGet(t, tx, "Strict"); d.ActiveVersion != nil || vs[0].RunInMode != "UserMode" {
		t.Fatalf("active %v, runInMode %q", d.ActiveVersion, vs[0].RunInMode)
	}
}

func TestActivateSupported(t *testing.T) {
	registerForTest(t, "variables", "start", "decisions", "recordUpdates")
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	tx, ctx := ownerTx(t), t.Context()
	recordCatalog(t, tx)
	for _, b := range [][]byte{fixture(t), append(fixture(t), '\n')} {
		if _, _, err := AddVersion(ctx, tx, "Watch", b, "005u1"); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Activate(ctx, tx, "watch", 2)
	if err != nil || !r.Supported || len(r.Reasons) != 0 {
		t.Fatalf("report %+v, err %v", r, err)
	}
	if d, _ := mustGet(t, tx, "Watch"); d.ActiveVersion == nil || *d.ActiveVersion != 2 {
		t.Fatalf("active_version %v", d.ActiveVersion)
	}
	// Replacing or deleting the active version is refused; the flow too.
	if err = PutVersion(ctx, tx, "Watch", 2, flowXML("x"), "005u1"); err == nil {
		t.Fatal("the active version was replaced")
	}
	if err = DeleteFlow(ctx, tx, "Watch"); !errors.Is(err, ErrActive) {
		t.Fatalf("DeleteFlow of an active flow: %v", err)
	}
	if err = Deactivate(ctx, tx, "WATCH"); err != nil {
		t.Fatal(err)
	}
	if d, _ := mustGet(t, tx, "Watch"); d.ActiveVersion != nil {
		t.Fatalf("still active: %d", *d.ActiveVersion)
	}
	if _, err = Activate(ctx, tx, "Watch", 1); err != nil {
		t.Fatal(err)
	}
	// Last: the failed statement aborts the transaction.
	err = DeleteVersion(ctx, tx, "Watch", 1)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23503" || pe.ConstraintName != "flow_definitions_active_version" {
		t.Fatalf("deleting the active version: %v", err)
	}
}
