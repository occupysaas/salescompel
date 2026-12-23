package outbox

import "testing"

// Mail queued in a cutover rehearsal stays queued (Plan 85).
func TestOutboxSkipsRehearsal(t *testing.T) {
	f := newFixture(t)
	rehearsal, real := f.tenant("a"), f.tenant("b")
	held, sent := f.insert(rehearsal, row{messageID: "<held@x>"}), f.insert(real, row{messageID: "<sent@x>"})
	_, err := f.admin.Exec(t.Context(), "UPDATE public.tenants SET rehearsal=true WHERE id=$1", rehearsal)
	must(t, err)
	f.drain(f.worker("w"))
	if got := f.get(rehearsal, held).State; got != "pending" {
		t.Fatalf("rehearsal mail is %s", got)
	}
	if got := f.get(real, sent).State; got != "sent" {
		t.Fatalf("other tenant's mail is %s", got)
	}
	if n := len(f.sender.ids()); n != 1 {
		t.Fatalf("sent %d messages", n)
	}
}
