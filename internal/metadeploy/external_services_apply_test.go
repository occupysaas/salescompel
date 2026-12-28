package metadeploy

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credentials"
	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// validateService validates the registration file as a deploy of it alone
// does and returns its step. The validating transaction is committed, as a
// deploy's validation ends before its apply begins.
func (f fixture) validateService(name, file string) *Step {
	f.t.Helper()
	a, err := mdapi.ReadZip(archive(f.t, map[string]string{"package.xml": manifestOf(externalServiceType), esPath(name): file}), mdapi.DefaultLimits)
	if err != nil {
		f.t.Fatal(err)
	}
	cs, _, invalid := Components(a)
	if invalid != "" || len(cs) != 1 {
		f.t.Fatal(invalid, cs)
	}
	var step *Step
	err = metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		catalog, err := metadata.LoadSnapshot(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		s := &Snapshot{Snapshot: catalog, User: "fixture", Tx: tx, Files: a.Files, creds: &credentialState{keys: f.Keys}}
		var ms []mdapi.DeployMessage
		ms, step = externalService(f.ctx, s, cs[0])
		if step == nil {
			f.t.Fatalf("validate %s: %+v", name, ms)
		}
		return nil
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return step
}

// TestExternalServiceApplyRechecksCounts: validate counts the registrations
// in the table, but the conversion of a registration stored before Plan 105
// runs outside the deploy queue (import load, the worker's start) and can
// add one between a deploy's validate and its apply. The apply counts again
// under the catalog lock and refuses the registration that would pass a
// limit (G105-20).
func TestExternalServiceApplyRechecksCounts(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	files := credentialFiles()
	files[esPath("Pets")] = registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true))
	mustSucceed(t, f.serviceDeploy(files, rollbackOnError))
	limits := extsvc.DefaultLimits()
	limits.Registrations = 2
	lowerServiceLimits(t, limits)

	step := f.validateService("Beta", registrationFile("Beta", "Api", petsSchema))
	f.storedComponent(externalServiceType, "Alpha", registrationFile("Alpha", "Api", petsSchema))
	var logs logLines
	if err := f.convertServices(&logs); err != nil {
		t.Fatal(err)
	}
	if got := f.scalar("select coalesce(string_agg(name, ',' order by name),'') from sc_setup.external_service_registrations where tenant_id=$1"); got != "Alpha,Pets" {
		t.Fatalf("registrations after the conversion %q, want Alpha,Pets", got)
	}
	catalog, setupRev := f.catalogRevision(), f.setupRevision()
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		_, _, err := step.Apply(f.ctx, tx)
		return err
	})
	const limit = "the organization would have 3 External Service registrations, more than the limit of 2"
	if err == nil || !strings.Contains(err.Error(), limit) {
		t.Fatalf("apply: %v, want %q", err, limit)
	}
	if got := f.scalar("select coalesce(string_agg(name, ',' order by name),'') from sc_setup.external_service_registrations where tenant_id=$1"); got != "Alpha,Pets" {
		t.Fatalf("registrations after the apply %q, want Alpha,Pets", got)
	}
	if f.catalogRevision() != catalog || f.setupRevision() != setupRev {
		t.Fatal("a refused apply bumped a revision")
	}

	t.Run("within the limits", func(t *testing.T) {
		limits.Registrations = 3
		lowerServiceLimits(t, limits)
		step := f.validateService("Gamma", registrationFile("Gamma", "Api", petsSchema))
		err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
			_, _, err := step.Apply(f.ctx, tx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

// TestExternalServiceApplyRechecksCredential: Setup deletes a Named
// Credential when no registration in the table names it, so a delete
// between a deploy's validate and its apply would leave the registration
// naming a credential that is gone. The apply takes the credential lock,
// which the Setup delete takes too, and finds the credential again.
func TestExternalServiceApplyRechecksCredential(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	mustSucceed(t, f.serviceDeploy(credentialFiles(), rollbackOnError))
	step := f.validateService("Beta", registrationFile("Beta", "Api", petsSchema))
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		if err := RefuseNamedCredentialInUse(f.ctx, tx, f.tenant, "Api"); err != nil {
			return err
		}
		deleted, err := credentials.DeleteNamed(f.ctx, tx, f.tenant, "Api")
		if err == nil && !deleted {
			t.Fatal("the Named Credential Api was not deleted")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		_, _, err := step.Apply(f.ctx, tx)
		return err
	})
	const want = "In field: namedCredential - no NamedCredential named Api found"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("apply: %v, want %q", err, want)
	}
	if n := f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1"); n != 0 {
		t.Fatalf("%d registrations stored", n)
	}
}

// TestLockCredentialsForRegistrations: a deploy that writes a registration
// holds the credential lock (35104) from the start of its apply, as one that
// writes a credential does.
func TestLockCredentialsForRegistrations(t *testing.T) {
	f := setup(t)
	ops := []operation{{c: mdapi.Component{Type: externalServiceType, FullName: "Beta"}}}
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		if err := lockCredentials(f.ctx, tx, f.tenant, ops); err != nil {
			return err
		}
		var held int
		err := tx.QueryRow(f.ctx, "select count(*) from pg_locks where locktype='advisory' and classid=35104 and pid=pg_backend_pid()").Scan(&held)
		if err == nil && held != 1 {
			t.Errorf("%d credential locks held, want 1", held)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
