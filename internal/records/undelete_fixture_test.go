package records

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
)

// binTx runs fn on a records.Tx bound to b's principal, in a transaction that
// commits only when fn succeeds.
func (b *binDB) binTx(p Principal, fn func(t *Tx) error) error {
	b.t.Helper()
	return b.attempt(func(db database) error {
		return fn(&Tx{db: db.(pgx.Tx), principal: p, catalog: *p.Catalog})
	})
}

func (b *binDB) undeleteAs(p Principal, ids ...string) []BinResult {
	b.t.Helper()
	var out []BinResult
	if err := b.binTx(p, func(t *Tx) error {
		var err error
		out, err = t.Undelete(b.ctx, ids)
		return err
	}); err != nil {
		b.t.Fatal("undelete", err)
	}
	if len(out) != len(ids) {
		b.t.Fatalf("undelete gave %d results for %d ids", len(out), len(ids))
	}
	return out
}

func (b *binDB) undelete(ids ...string) []BinResult {
	b.t.Helper()
	return b.undeleteAs(b.p, ids...)
}

func (b *binDB) empty(ids ...string) []BinResult {
	b.t.Helper()
	var out []BinResult
	if err := b.binTx(b.p, func(t *Tx) error {
		var err error
		out, err = t.EmptyRecycleBin(b.ctx, ids)
		return err
	}); err != nil {
		b.t.Fatal("empty", err)
	}
	return out
}

// standardUser adds an active Standard User and rebuilds the sharing
// closure, and returns a principal for them with the given org-wide defaults.
func (b *binDB) standardUser(id string, owd map[string]string) Principal {
	b.t.Helper()
	b.do(func(db database) {
		if _, err := db.Exec(b.ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')",
			id, b.p.Tenant, strings.ToLower(id)+"@example.invalid"); err != nil {
			b.t.Fatal(err)
		}
		if _, err := db.Exec(b.ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,$2,$3,$3,'User','std',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='Standard User'`,
			id, b.p.Tenant, strings.ToLower(id)+"@example.invalid"); err != nil {
			b.t.Fatal(err)
		}
		if err := RebuildSharing(b.ctx, db, b.p.Tenant); err != nil {
			b.t.Fatal(err)
		}
	})
	return Principal{Tenant: b.p.Tenant, User: id, Catalog: b.p.Catalog, Perms: policytest.StandardUser(b.p.Catalog.Objects), Sharing: policy.NewSharing(owd)}
}

// failed asserts one failed result with the code and message.
func failed(b *binDB, r BinResult, id, code, message string) {
	b.t.Helper()
	if r.Success || r.ID != id || r.Err == nil || r.Err.Code != code || r.Err.Message != message {
		b.t.Fatalf("result %+v (err %+v), want %s failed %s %q", r, r.Err, id, code, message)
	}
}

func succeeded(b *binDB, r BinResult, id string) {
	b.t.Helper()
	if !r.Success || r.ID != id || r.Err != nil {
		b.t.Fatalf("result %+v (err %+v), want %s restored", r, r.Err, id)
	}
}
