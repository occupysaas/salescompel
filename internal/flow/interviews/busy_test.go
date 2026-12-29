package interviews

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
)

// setMark gives the run id the busy mark token until until, as the owner.
func (f *fixture) setMark(id, token string, until time.Time) {
	f.t.Helper()
	f.owner(func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, "UPDATE sc_flow.interviews SET busy_token=$3,busy_until=$4 WHERE tenant_id=$1 AND id=$2", f.c.Tenant, id, token, until)
		return err
	})
}

// busyRow is what a busy mark may change of a saved run.
type busyRow struct {
	revision     int64
	state, token string    // token is "" when unmarked
	until        time.Time // zero when unmarked
}

func (a busyRow) equal(b busyRow) bool {
	return a.revision == b.revision && a.state == b.state && a.token == b.token && a.until.Equal(b.until)
}

// saved reads the run id; false when it is gone.
func (f *fixture) saved(id string) (busyRow, bool) {
	f.t.Helper()
	var x busyRow
	var until *time.Time
	err := f.root.QueryRow(f.ctx, "SELECT revision,state,coalesce(busy_token,''),busy_until FROM sc_flow.interviews WHERE tenant_id=$1 AND id=$2",
		f.c.Tenant, id).Scan(&x.revision, &x.state, &x.token, &until)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, false
	}
	check(f.t, err)
	if until != nil {
		x.until = *until
	}
	return x, true
}

// prune runs Prune at now.
func (f *fixture) prune(now time.Time) {
	f.t.Helper()
	f.c.Now = now
	f.do(func(q request) (Run, error) { return Run{}, Prune(q.ctx, q.tx, q.c.Tenant, q.c.Now) })
}

// TestScreenStepBusy: while a step of the run is marked busy, every step and
// the discard are refused with ErrBusy and change nothing; a reload still
// answers (Review Focus 7).
func TestScreenStepBusy(t *testing.T) {
	f := setup(t)
	r := f.do(start("busy"))
	paused := f.do(pause(f.do(start("paused"))))
	until := f.c.Now.Add(time.Minute)
	f.setMark(r.ID, "other-step", until)
	f.setMark(paused.ID, "other-step", until)
	before, _ := f.saved(r.ID)
	pausedBefore, _ := f.saved(paused.ID)
	for i, fn := range []action{next(r), previous(r), pause(r), discard(r), resume(paused), discard(paused)} {
		if _, err := f.request(fn); !errors.Is(err, ErrBusy) {
			t.Fatalf("operation %d: %v", i, err)
		}
	}
	if got := f.do(get(r)); got.Revision != r.Revision || got.Screen == nil || got.Screen.Name != "S1" {
		t.Fatal(got)
	}
	if got := f.do(get(paused)); got.Revision != paused.Revision || got.Status != "paused" {
		t.Fatal(got)
	}
	if got, ok := f.saved(r.ID); !ok || !got.equal(before) || got.token != "other-step" {
		t.Fatalf("%+v, want %+v", got, before)
	}
	if got, ok := f.saved(paused.ID); !ok || !got.equal(pausedBefore) {
		t.Fatalf("%+v, want %+v", got, pausedBefore)
	}
	f.accounts(0)
}

// TestScreenGetBusy: a reload of a run whose step is marked busy never fails
// or deletes the run, even when its screen can't be described: it is
// refused (ErrBusy). Past the expiry it clears the mark and fails the run as
// any reload does.
func TestScreenGetBusy(t *testing.T) {
	f := setup(t)
	// With no access to Account the choice set on S1 is empty; once access is
	// granted, the saved input is bound to the Id filter and S1 can't be
	// described (as TestScreenChoiceQueryFailure's Get case).
	f.perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true}})
	xml := strings.Replace(f.xml, "<targetReference>Make</targetReference>", "<targetReference>S2</targetReference>", 1)
	xml = strings.Replace(xml, "<interviewLabel>", accountChoiceSet+"<interviewLabel>", 1)
	marker := "<fields><name>Intro</name>"
	f.deploy(strings.Replace(xml, marker, accountChoiceField+marker, 1))
	r := f.do(func(q request) (Run, error) {
		return Start(q.ctx, q.rtx, q.tx, q.c, "Probe", "one", map[string]json.RawMessage{"recordId": []byte(`"not-an-id"`)})
	})
	f.perms = policytest.Admin()
	f.setMark(r.ID, "other-step", f.c.Now.Add(time.Minute))
	before, _ := f.saved(r.ID)
	if _, err := f.request(get(r)); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if got, ok := f.saved(r.ID); !ok || !got.equal(before) {
		t.Fatalf("%+v %t, want %+v", got, ok, before)
	}
	f.failures(0)
	f.setMark(r.ID, "other-step", f.c.Now.Add(-time.Second))
	f.screenFailed(f.do(get(r)), "S1", "INVALID_QUERY_FILTER_OPERATOR", 0)
}

// TestScreenStepBusyExpired: a reload past the mark's expiry clears it, and
// so does a submit, which runs the step from the saved state.
func TestScreenStepBusyExpired(t *testing.T) {
	f := setup(t)
	reloaded := f.do(start("reloaded"))
	f.setMark(reloaded.ID, "lost-step", f.c.Now.Add(-time.Second))
	if got := f.do(get(reloaded)); got.Revision != reloaded.Revision || got.Screen == nil || got.Screen.Name != "S1" {
		t.Fatal(got)
	}
	if got, ok := f.saved(reloaded.ID); !ok || got.token != "" || !got.until.IsZero() || got.revision != reloaded.Revision {
		t.Fatalf("%+v", got)
	}
	r := f.do(start("expired"))
	f.setMark(r.ID, "lost-step", f.c.Now.Add(-time.Second))
	moved := f.do(next(r))
	if moved.Status != "running" || moved.Revision != r.Revision+1 || moved.Screen == nil || moved.Screen.Name != "S2" {
		t.Fatal(moved)
	}
	if got, ok := f.saved(r.ID); !ok || got.token != "" || !got.until.IsZero() || got.revision != moved.Revision {
		t.Fatalf("%+v", got)
	}
	f.accounts(1)
}

// TestScreenStepBusyPrune: Prune clears an expired mark and keeps an
// unexpired one, and keeps a run idle over a day while a step of it is
// marked busy.
func TestScreenStepBusyPrune(t *testing.T) {
	f := setup(t)
	base := f.c.Now
	expired := f.do(start("expired"))
	marked := f.do(start("marked"))
	resumed := f.do(resume(f.do(pause(f.do(start("resumed"))))))
	f.setMark(expired.ID, "expired-step", base.Add(time.Hour-time.Second))
	until := base.Add(2 * time.Hour)
	f.setMark(marked.ID, "marked-step", until)
	f.prune(base.Add(time.Hour))
	if got, ok := f.saved(expired.ID); !ok || got.token != "" || !got.until.IsZero() {
		t.Fatalf("the expired mark: %+v %t", got, ok)
	}
	if got, ok := f.saved(marked.ID); !ok || got.token != "marked-step" || !got.until.Equal(until) {
		t.Fatalf("the unexpired mark: %+v %t", got, ok)
	}
	f.setMark(marked.ID, "marked-step", base.Add(26*time.Hour))
	f.setMark(resumed.ID, "resumed-step", base.Add(26*time.Hour))
	f.prune(base.Add(25 * time.Hour))
	if _, ok := f.saved(expired.ID); ok {
		t.Fatal("an idle run without a mark was kept")
	}
	if got, ok := f.saved(marked.ID); !ok || got.token != "marked-step" {
		t.Fatalf("a run whose step is in progress: %+v %t", got, ok)
	}
	// A resumed run idle over a day returns to paused, but not while a step
	// of it is marked busy: its revision would change under the step.
	if got, ok := f.saved(resumed.ID); !ok || got.token != "resumed-step" || got.revision != resumed.Revision {
		t.Fatalf("a resumed run whose step is in progress: %+v %t", got, ok)
	}
	f.count("sc_flow.interviews", 2)
}

// TestScreenStartBusy: a start of a claimed request id is refused while the
// claim is marked busy; once the mark has expired, a claim that never saved
// is started afresh.
func TestScreenStartBusy(t *testing.T) {
	f := setup(t)
	r := f.do(start("claimed"))
	f.setMark(r.ID, "start-step", f.c.Now.Add(time.Minute))
	if _, err := f.request(start("claimed")); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	f.owner(func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, "UPDATE sc_flow.interviews SET state='',busy_until=$3 WHERE tenant_id=$1 AND id=$2", f.c.Tenant, r.ID, f.c.Now.Add(-time.Second))
		return err
	})
	again := f.do(start("claimed"))
	if again.Status != "running" || again.Revision != 1 || again.Screen == nil || again.Screen.Name != "S1" {
		t.Fatal(again)
	}
	if got, ok := f.saved(again.ID); !ok || got.token != "" || !got.until.IsZero() || got.state == "" {
		t.Fatalf("%+v %t", got, ok)
	}
	f.count("sc_flow.interviews", 1)
}

// TestScreenStepLostMark: a session whose token isn't the row's mark can't
// save, delete or mark the row (ErrStepLost), and changes nothing.
func TestScreenStepLostMark(t *testing.T) {
	f := setup(t)
	r := f.do(start("lost"))
	f.setMark(r.ID, "taken-over", f.c.Now.Add(time.Minute))
	before, _ := f.saved(r.ID)
	f.do(func(q request) (Run, error) {
		s, err := open(q.ctx, q.rtx, q.tx, q.c, r.ID, "running")
		if err != nil {
			return Run{}, err
		}
		for _, token := range []string{"this-step", ""} {
			s.token = token
			if err := s.save(s.state, "running", "", false, true); !errors.Is(err, ErrStepLost) {
				return Run{}, fmt.Errorf("save with %q: %v", token, err)
			}
			if err := s.delete(); !errors.Is(err, ErrStepLost) {
				return Run{}, fmt.Errorf("delete with %q: %v", token, err)
			}
		}
		s.token = "this-step"
		if err := s.mark(q.ctx, q.tx, time.Second); !errors.Is(err, ErrStepLost) {
			return Run{}, fmt.Errorf("mark: %v", err)
		}
		return Run{}, nil
	})
	if got, ok := f.saved(r.ID); !ok || !got.equal(before) {
		t.Fatalf("%+v, want %+v", got, before)
	}
}
