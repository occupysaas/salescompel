package gate

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/mail"
	"salescompel/internal/migration"
)

func TestGateDecision(t *testing.T) {
	for _, tc := range []struct {
		level string
		class Class
		want  bool
	}{
		{"none", User, false}, {"system", User, false}, {"all", User, true},
		{"none", System, false}, {"system", System, true}, {"all", System, true},
		{"all", 0, false}, {"all", 3, false}, {"all", -1, false},
		{"", User, false}, {"ALL", User, false}, {"open", User, false},
		{"", System, false}, {"ALL", System, false}, {"open", System, false},
	} {
		if got := allowed(tc.level, tc.class); got != tc.want {
			t.Errorf("allowed(%q, %d) = %v", tc.level, tc.class, got)
		}
	}
}

type countSender struct{ n int }

func (*countSender) Enabled() bool                              { return true }
func (s *countSender) Send(context.Context, mail.Message) error { s.n++; return nil }

func TestGateEnabled(t *testing.T) {
	if New(nil).Enabled() || New(mail.Disabled{}).Enabled() || !New(&countSender{}).Enabled() {
		t.Fatal("Enabled differs from the transport's")
	}
}

// begin is a transaction with the server's own rights, scoped to a new tenant
// that has no settings; it is rolled back when the test ends.
func begin(t *testing.T, tenant string) pgx.Tx {
	t.Helper()
	ctx := t.Context()
	p, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := migration.Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	exec(t, tx, "INSERT INTO tenants(id) VALUES($1)", tenant)
	exec(t, tx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
	exec(t, tx, "SET LOCAL ROLE salescompel_records")
	return tx
}

func exec(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(sql, err)
	}
}

func TestGateFailsClosed(t *testing.T) {
	const tenant = "gate-closed"
	tx := begin(t, tenant)
	sender := &countSender{}
	for _, class := range []Class{User, System} {
		if p, err := New(sender).Authorize(t.Context(), tx, tenant, class); !errors.Is(err, ErrBlocked) || p != nil {
			t.Fatalf("no settings, class %d: %v %v", class, p, err)
		}
	}
	exec(t, tx, "INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES($1,'all','00000000c105')", tenant)
	if p, err := New(sender).Authorize(t.Context(), tx, tenant, 0); !errors.Is(err, ErrBlocked) || p != nil {
		t.Fatalf("zero class: %v %v", p, err)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p, err := New(sender).Authorize(t.Context(), tx, tenant, User); err == nil || errors.Is(err, ErrBlocked) || p != nil {
		t.Fatalf("closed transaction: %v %v", p, err)
	}
	if sender.n != 0 {
		t.Fatalf("sent %d messages", sender.n)
	}
}

func TestPermitIsForOneMessage(t *testing.T) {
	const tenant = "gate-permit"
	tx := begin(t, tenant)
	exec(t, tx, "INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES($1,'all','00000000be11')", tenant)
	sender := &countSender{}
	p, err := New(sender).Authorize(t.Context(), tx, tenant, User)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Deliver(t.Context(), mail.Message{}); err != nil {
		t.Fatal(err)
	}
	if err := p.Deliver(t.Context(), mail.Message{}); err == nil || sender.n != 1 {
		t.Fatalf("second delivery: %v, sent %d", err, sender.n)
	}
}
