package interviews

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/policy"
)

var errRollBack = errors.New("roll back")

func (f *fixture) revision(r Run) int64 {
	f.t.Helper()
	return f.do(get(r)).Revision
}

func TestScreenStepCommitsTogether(t *testing.T) {
	f := setup(t)
	r := f.do(start("one"))
	_, err := f.request(func(q request) (Run, error) {
		moved, err := Next(q.ctx, q.rtx, q.tx, q.c, r.ID, r.Revision, next1)
		if err != nil || moved.Screen.Name != "S2" {
			t.Fatal(moved, err)
		}
		return moved, errRollBack
	})
	if !errors.Is(err, errRollBack) {
		t.Fatal(err)
	}
	f.accounts(0)
	if got := f.do(get(r)); got.Revision != r.Revision || got.Screen.Name != "S1" {
		t.Fatal(got)
	}
	moved := f.do(next(r))
	f.accounts(1)
	if moved.Revision != r.Revision+1 || moved.Screen.Name != "S2" || !moved.Changed {
		t.Fatal(moved)
	}
}

func TestScreenStepStaleRevision(t *testing.T) {
	f := setup(t)
	r := f.do(start("one"))
	moved := f.do(next(r))
	_, err := f.request(next(r))
	var stale *StaleError
	if !errors.As(err, &stale) {
		t.Fatal(err)
	}
	if stale.Current.Screen.Name != "S2" || stale.Current.Revision != moved.Revision {
		t.Fatal(stale.Current)
	}
	f.accounts(1)
	for i, fn := range []action{previous(r), pause(r), resume(r)} {
		if _, err := f.request(fn); !errors.As(err, &stale) {
			t.Fatalf("operation %d: %v", i, err)
		}
	}
	if f.revision(moved) != moved.Revision {
		t.Fatal("a stale request changed the run")
	}
}

func TestScreenStepConcurrent(t *testing.T) {
	f := setup(t)
	r := f.do(start("one"))
	rs, errs := f.race(next(r))
	var stale *StaleError
	won := 0
	for i, err := range errs {
		switch {
		case err == nil:
			won++
			if rs[i].Screen.Name != "S2" {
				t.Fatal(rs[i])
			}
		case errors.As(err, &stale):
			if stale.Current.Screen.Name != "S2" {
				t.Fatal(stale.Current)
			}
		default:
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatalf("%d steps won, want 1: %v", won, errs)
	}
	f.accounts(1)
}

func TestScreenStepAnswerError(t *testing.T) {
	f := setup(t)
	r := f.do(start("one"))
	_, err := f.request(func(q request) (Run, error) {
		return Next(q.ctx, q.rtx, q.tx, q.c, r.ID, r.Revision, nil)
	})
	var bad *AnswerError
	if !errors.As(err, &bad) || len(bad.Fields) == 0 || bad.Fields[0].Code != "REQUIRED" {
		t.Fatal(err)
	}
	f.accounts(0)
	if f.revision(r) != r.Revision {
		t.Fatal("refused answers changed the run")
	}
}

func TestScreenStepUsesCurrentAccess(t *testing.T) {
	f := setup(t)
	r := f.do(start("one"))
	f.perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true},
		Objects: map[string]policy.ObjectAccess{"Account": {Read: true}}})
	failed := f.do(next(r))
	if failed.Status != "failed" || failed.Screen != nil {
		t.Fatal(failed)
	}
	f.accounts(0)
	f.absent(r)
	f.failures(1)
	var code, source, element string
	check(t, f.root.QueryRow(f.ctx, "SELECT code,source,element FROM sc_flow.interview_failures WHERE tenant_id=$1", f.c.Tenant).Scan(&code, &source, &element))
	if code != "INSUFFICIENT_ACCESS" && code != "INSUFFICIENT_ACCESS_OR_READONLY" || source != "screen" || element != "Make" {
		t.Fatal(code, source, element)
	}
}

func TestScreenPauseResume(t *testing.T) {
	f := setup(t)
	r := f.do(start("one"))
	if list := f.paused(); len(list) != 0 {
		t.Fatal("never-paused run listed", list)
	}
	_, err := f.request(resume(r))
	invalid(t, err)
	p := f.do(pause(r))
	if p.Status != "paused" || p.Reason != "draft" || p.Revision != r.Revision+1 || p.Screen != nil || p.ExpiresAt == nil ||
		!p.ExpiresAt.Equal(f.c.Now.AddDate(0, 0, 90)) || len(p.PausedText) == 0 || p.PausedText[0].Text != "P72 paused text" {
		t.Fatalf("%+v", p)
	}
	if list := f.paused(); len(list) != 1 || list[0].ID != r.ID || list[0].Reason != "draft" {
		t.Fatal(list)
	}
	for i, fn := range []action{next(p), previous(p), pause(p)} {
		if _, err := f.request(fn); err == nil {
			t.Fatalf("operation %d worked on a paused run", i)
		} else {
			invalid(t, err)
		}
	}
	back := f.do(resume(p))
	if back.Status != "running" || back.Revision != p.Revision+1 || back.Screen.Name != "S1" {
		t.Fatalf("%+v", back)
	}
	list := f.paused()
	if len(list) != 1 || list[0].ID != r.ID || list[0].Revision != back.Revision || list[0].Reason != "draft" ||
		list[0].ExpiresAt == nil || !list[0].ExpiresAt.Equal(back.UpdatedAt.Add(pausedTTL)) {
		t.Fatal("resumed run missing from saved list", list)
	}
	owner := f.c.User
	f.otherUser()
	if list := f.paused(); len(list) != 0 {
		t.Fatal("another user's resumed run listed", list)
	}
	f.c.User = owner
	f.c.Now = f.c.Now.Add(time.Hour)
	saved := f.do(get(back))
	again := f.do(resume(list[0]))
	if !reflect.DeepEqual(again, saved) {
		t.Fatalf("second resume changed the saved run: %+v", again)
	}
	var number any
	for _, field := range again.Screen.Fields {
		if field.Name == "Num" {
			number = field.Value
		}
	}
	if fmt.Sprint(number) != "12" {
		t.Fatalf("saved Num = %v, want 12", number)
	}
	var stale *StaleError
	if _, err := f.request(resume(p)); !errors.As(err, &stale) || stale.Current.Revision != again.Revision {
		t.Fatal("old Resume revision:", err)
	}
	long := strings.Repeat("x", 256)
	_, err = f.request(func(q request) (Run, error) {
		return Pause(q.ctx, q.rtx, q.tx, q.c, again.ID, again.Revision, nil, long)
	})
	invalid(t, err)
	second := f.do(next(again)) // S2 pauses, S3 doesn't
	third := f.do(func(q request) (Run, error) {
		return Next(q.ctx, q.rtx, q.tx, q.c, second.ID, second.Revision, nil)
	})
	if third.Screen.Name != "S3" {
		t.Fatal(third)
	}
	_, err = f.request(pause(third))
	invalid(t, err)
	if list := f.paused(); len(list) != 1 || list[0].Status != "running" || list[0].Revision != third.Revision {
		t.Fatal("refused pause changed the saved run", list)
	}
	finished := f.do(func(q request) (Run, error) {
		return Next(q.ctx, q.rtx, q.tx, q.c, third.ID, third.Revision, nil)
	})
	if finished.Status != "finished" || len(f.paused()) != 0 {
		t.Fatal("finishing should remove the saved run", finished)
	}
}

func TestScreenResumeUnavailable(t *testing.T) {
	f := setup(t)
	paused := f.do(pause(f.do(start("one"))))
	f.owner(func(tx pgx.Tx) error { return flow.Deactivate(f.ctx, tx, "Probe") })
	for i, fn := range []action{resume(paused), get(paused), next(paused)} {
		if _, err := f.request(fn); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("operation %d: %v", i, err)
		}
	}
	if list := f.paused(); len(list) != 1 {
		t.Fatal("a run of a deactivated flow must stay listed", list)
	}

	f.owner(func(tx pgx.Tx) error {
		if _, err := flow.Activate(f.ctx, tx, "Probe", 1); err != nil {
			return err
		}
		_, err := tx.Exec(f.ctx, "UPDATE sc_catalog.flow_versions SET content='not xml'::bytea WHERE tenant_id=$1", f.c.Tenant)
		return err
	})
	if _, err := f.request(resume(paused)); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	f.owner(func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, "UPDATE sc_catalog.flow_versions SET content=$2 WHERE tenant_id=$1", f.c.Tenant, []byte(f.xml))
		return err
	})
	n := f.deploy(f.xml + " ")
	if n != 2 {
		t.Fatal(n)
	}
	f.owner(func(tx pgx.Tx) error {
		if err := flow.DeleteVersion(f.ctx, tx, "Probe", 1); !errors.Is(err, flow.ErrSavedRuns) {
			return fmt.Errorf("delete a version with a paused run: %w", err)
		}
		// Before that was refused, a deploy could leave a run without its version.
		_, err := tx.Exec(f.ctx, "DELETE FROM sc_catalog.flow_versions WHERE tenant_id=$1 AND version_number=1", f.c.Tenant)
		return err
	})
	if _, err := f.request(resume(paused)); !errors.Is(err, ErrUnavailable) {
		t.Fatal("the version is gone:", err)
	}
	f.do(discard(paused))
	f.absent(paused)
}

func TestScreenNewVersionActivated(t *testing.T) {
	f := setup(t)
	r := f.do(start("one"))
	// Version 2 skips the create, so a run on it would show S2 without an Account.
	skip := strings.Replace(f.xml, "<allowPause>true</allowPause><connector><targetReference>Make</targetReference></connector>",
		"<allowPause>true</allowPause><connector><targetReference>S3</targetReference></connector>", 1)
	if skip == f.xml {
		t.Fatal("test flow didn't change")
	}
	f.deploy(skip)
	moved := f.do(next(r))
	if moved.Screen.Name != "S2" {
		t.Fatal(moved)
	}
	f.accounts(1)
	fresh := f.do(start("two"))
	if next2 := f.do(next(fresh)); next2.Screen.Name != "S3" {
		t.Fatal(next2)
	}
	f.accounts(1)
}

// A screen that can't be described fails the step, and the step's own
// record changes go with it. The failure is logged once, with the screen.
func TestScreenDescribeFailure(t *testing.T) {
	f := setup(t)
	// A formula that fails when it is read, shown in the second screen.
	broken := strings.Replace(f.xml, "<interviewLabel>", `<formulas><name>Boom</name><dataType>Number</dataType><expression>VALUE("abc")</expression></formulas><interviewLabel>`, 1)
	broken = strings.Replace(broken, "Made {!Make}", "Made {!Boom}", 1)
	f.deploy(broken)
	r := f.do(start("one"))
	failed := f.do(next(r))
	if failed.Status != "failed" {
		t.Fatalf("%+v", failed)
	}
	f.accounts(0)
	f.absent(r)
	f.failures(1)
	var source, element, kind string
	check(t, f.root.QueryRow(f.ctx, "SELECT source,element,element_kind FROM sc_flow.interview_failures WHERE tenant_id=$1", f.c.Tenant).Scan(&source, &element, &kind))
	if source != "screen" || element != "S2" || kind != "screens" {
		t.Fatal(source, element, kind)
	}
}
