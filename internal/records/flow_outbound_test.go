package records

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func TestQueueOutbound(t *testing.T) {
	b := queueFixture(t)
	if err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		_, err := metadata.CreateStoredFieldTx(b.ctx, tx, b.p.Tenant, "Account", []byte(`{"name":"Cipher__c","label":"Cipher","type":"EncryptedText"}`))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	installMessages(b, "Account", map[string]string{"Sent": "Name", "Off": "Name", "Secret": "Cipher__c"}, nil)
	account := b.create("Account", map[string]any{"Name": "yes"})
	contact := b.create("Contact", map[string]any{"LastName": "yes"})

	for _, tc := range []struct {
		what, object, name, record string
		queued                     int
		refused                    string
	}{
		{"on", "Account", "Sent", account, 1, ""},
		{"in another case", "account", "sENT", account, 1, ""},
		{"off", "Account", "Off", account, 0, ""},
		{"missing", "Account", "Gone", account, 0, "The outbound message Account.Gone doesn't exist or can't be sent."},
		{"a field that can't be sent", "Account", "Secret", account, 0, "The outbound message Account.Secret doesn't exist or can't be sent."},
		{"a record of another object", "Account", "Sent", contact, 0, "The outbound message Account.Sent doesn't exist or can't be sent."},
		{"no record", "Account", "Sent", "", 0, "The outbound message Account.Sent doesn't exist or can't be sent."},
	} {
		t.Run(tc.what, func(t *testing.T) {
			before := len(b.deliveries(""))
			if err := b.attempt(func(db database) error {
				ctx, a := (&Tx{db: db.(pgx.Tx), principal: b.p, catalog: *b.p.Catalog}).Automation(BeginUnit(b.ctx))
				err := a.QueueOutbound(ctx, tc.object, tc.record, tc.name, queueNow)
				var api *APIError
				if tc.refused == "" && err != nil || tc.refused != "" && (!errors.As(err, &api) || api.Status != 400 || api.Code != "UNKNOWN_EXCEPTION" || api.Message != tc.refused) {
					t.Errorf("got %v, want %q", err, tc.refused)
				}
				// A callout may follow only what wrote nothing.
				if a.Written() != (tc.queued > 0) {
					t.Errorf("written = %v", a.Written())
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if got := b.deliveries(""); len(got)-before != tc.queued {
				t.Fatalf("queued %d, want %d", len(got)-before, tc.queued)
			}
		})
	}
	for _, d := range b.deliveries("") {
		if d.Record != account || d.Message != "Sent" || !d.Due.Equal(queueNow) || !d.Expires.Equal(queueNow.Add(OutboundLifetime)) {
			t.Errorf("got %+v", d)
		}
	}
}

// Work that is undone sends nothing, and a callout may follow it again.
func TestQueueOutboundIsUndone(t *testing.T) {
	b := queueFixture(t)
	installMessages(b, "Account", map[string]string{"Sent": "Name"}, nil)
	id := b.create("Account", map[string]any{"Name": "yes"})
	if err := b.attempt(func(db database) error {
		ctx := BeginUnit(b.ctx)
		sp, err := (&unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}).Begin(ctx)
		if err != nil {
			return err
		}
		ctx, a := (&Tx{db: sp, principal: b.p, catalog: *b.p.Catalog}).Automation(ctx)
		if err = a.QueueOutbound(ctx, "Account", id, "Sent", queueNow); err != nil {
			return err
		}
		if !a.Written() {
			t.Error("the unit doesn't know that it wrote")
		}
		if err = sp.Rollback(ctx); err != nil {
			return err
		}
		if a.Written() {
			t.Error("the unit still counts the write that was undone")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	b.wantDeliveries("", 0, "after a rollback")
}
