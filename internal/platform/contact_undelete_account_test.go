package platform

import (
	"context"
	"fmt"
	"testing"
)

// Account delete takes the Account before its Opportunities. An undelete
// must reserve that Account before restoring a Contact or its Task.
func TestContactUndeleteWithLinkVsAccountDelete(t *testing.T) {
	f := newWriteFixture(t)
	c, _, task := contactLookupOpportunity(t, f)
	if err := deleteAs(t, f, f.user, "Task", task); err != nil {
		t.Fatal(err)
	}
	if err := deleteAs(t, f, f.user, "Contact", c); err != nil {
		t.Fatal(err)
	}
	accountDeleteWinsUndelete(t, f, c)
}

func TestContactUndeleteWithLinkVsAccountDeleteWithTask(t *testing.T) {
	f := newWriteFixture(t)
	c, _, _ := contactLookupOpportunity(t, f)
	if err := deleteAs(t, f, f.user, "Contact", c); err != nil {
		t.Fatal(err)
	}
	accountDeleteWinsUndelete(t, f, c)
}

func accountDeleteWinsUndelete(t *testing.T, f writeFixture, c string) {
	t.Helper()
	runActivityContenders(t, f, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.account,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Delete(ctx, "Account", f.account)
		}, func(ctx context.Context, s *Store, p Principal) error {
			result, err := s.recordTx(p).Undelete(ctx, []string{c})
			if err != nil {
				return err
			}
			if len(result) != 1 || result[0].Err == nil || result[0].Err.Code != "UNDELETE_FAILED" {
				return fmt.Errorf("expected deleted parent refusal, got %+v", result)
			}
			return nil
		})
}
