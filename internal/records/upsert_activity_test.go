package records

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// A match that only appears once the rows are locked has no locked parent.
func TestLockUpsertParentLateMatch(t *testing.T) {
	b := newBinDB(t)
	account := b.create("Account", map[string]any{"Name": "Parent"})
	const missing = "00T000000000000AAA"
	b.do(func(db database) {
		recheck, err := lockUpsertParent(b.ctx, db, b.p, b.object("Task"), true, Field{}, missing, "", map[string]any{"WhatId": account})
		if err != nil {
			t.Fatal(err)
		}
		if err = recheck(nil); err != nil {
			t.Fatal("no match:", err)
		}
		var api *APIError
		if err = recheck([]string{missing}); !errors.As(err, &api) || api.Status != 409 {
			t.Fatal("late match:", err)
		}
	})
}

// A caller without a user doesn't own a record without an owner.
func TestFollowerTransferNoOwner(t *testing.T) {
	b := newBinDB(t)
	b.do(func(db database) {
		p := Principal{Tenant: b.p.Tenant, Catalog: b.p.Catalog}
		if err := followerTransfer(b.ctx, db, p, b.object("Attachment"), ""); !errors.Is(err, errInsufficientAccess) {
			t.Fatal(err)
		}
	})
}

// rowErrorDB fails every single-row read, as an aborted transaction does.
type rowErrorDB struct {
	database
	err error
}

type errorRow struct{ err error }

func (r errorRow) Scan(...any) error { return r.err }

func (d rowErrorDB) QueryRow(context.Context, string, ...any) pgx.Row { return errorRow{d.err} }

// A storage error while the parent is checked is returned with its cause, so
// that a caller such as Bulk can tell a lock conflict and retry.
func TestLockUpsertParentStorageError(t *testing.T) {
	b := newBinDB(t)
	account := b.create("Account", map[string]any{"Name": "Parent"})
	task := b.create("Task", map[string]any{"Subject": "Call"})
	b.do(func(db database) {
		failing := rowErrorDB{db, &pgconn.PgError{Code: "40P01"}}
		_, err := lockUpsertParent(b.ctx, failing, b.p, b.object("Task"), true, Field{}, task, "", map[string]any{"WhatId": account})
		var cause *pgconn.PgError
		if !errors.As(err, &cause) || cause.Code != "40P01" {
			t.Fatal(err)
		}
	})
}
