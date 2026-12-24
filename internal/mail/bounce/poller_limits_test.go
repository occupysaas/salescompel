package bounce

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mail/pop3/pop3test"
)

// Whatever is in the mailbox, newer reports are applied and deleted.

func TestPollNoticesDontWedge(t *testing.T) {
	for name, message := range map[string]string{
		"delayed":  edit(t, readFile(t, "failed.eml"), "Action: failed", "Action: delayed"),
		"no parse": edit(t, readFile(t, "failed.eml"), "Action: failed", "Action failed"),
		"reply":    readFile(t, "auto-reply.eml"),
		"used":     readFile(t, "failed.eml"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPolled(t, &pop3test.Server{})
			for range 200 {
				p.box.Add(message)
			}
			p.box.Add(numbered(t, 7))
			extra := 0
			if name == "used" {
				extra = 200 // known to the store, which does nothing with them
			}
			p.round(extra, 1)
			p.round(extra+1, 0)
		})
	}
}

func TestPollPanicsDontWedge(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	good := map[string]bool{}
	p.apply = func(r Report) (bool, error) {
		if !good[r.Token] {
			panic("ada@example.com")
		}
		return true, nil
	}
	add := func(i int) {
		m := numbered(t, i)
		r, err := ParseReport(strings.NewReader(m), p.Base)
		if err != nil {
			t.Fatal(err)
		}
		good[r.Token] = true
		p.box.Add(m)
	}
	bad := []string{}
	for range 200 {
		bad = append(bad, p.box.Add(readFile(t, "failed.eml")))
	}
	add(1)
	p.round(0, 201)
	p.after(time.Minute).round(1, 200)
	total := func() (n int) {
		for _, uid := range bad {
			n += p.box.Reads(uid)
		}
		return n
	}
	p.after(8*time.Minute).round(1, 200)
	if total() != 200 {
		t.Fatalf("%d reads before they are due", total())
	}
	add(2)
	for i, reads := range []int{250, 300, 350, 400, 400} {
		p.after(time.Minute).round(2, 200)
		if total() != reads {
			t.Fatalf("round %d: %d reads, want %d", i, total(), reads)
		}
	}
	if log := strings.Join(p.logs, "\n"); strings.Contains(log, "ada") || !strings.Contains(log, "panic of type string") {
		t.Fatal("the log holds the panic's value or no panic")
	}
}

// A message whose reading ends the session blocks three rounds, not more.
func TestPollBrokenMessage(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	bad := p.box.Add(readFile(t, "failed.eml"))
	p.box.Add(numbered(t, 1))
	p.box.Do(func() { p.box.Broken = bad })
	for range 3 {
		if err := p.Round(t.Context()); err == nil {
			t.Fatal("no error")
		}
	}
	p.round(1, 1)
}

func TestPollLimits(t *testing.T) {
	t.Run("reports", func(t *testing.T) {
		t.Parallel()
		p := newPolled(t, &pop3test.Server{})
		for i := range 250 {
			p.box.Add(numbered(t, i))
		}
		p.round(200, 50)
		if p.box.UIDs()[0] != "uid-201" {
			t.Fatal("not the oldest first")
		}
		p.round(250, 0)
	})
	t.Run("foreign mail", func(t *testing.T) {
		t.Parallel()
		p := newPolled(t, &pop3test.Server{})
		for range 2100 {
			p.box.Add(foreignMail)
		}
		p.box.Add(readFile(t, "failed.eml"))
		p.round(0, 2101)
		for range 2100 {
			p.box.Add(foreignMail)
		}
		p.round(1, 4200)
	})
}

// A round that has used half of its bytes or time stops and still deletes what
// it settled.
func TestPollStopsBeforeItsLimits(t *testing.T) {
	large := edit(t, readFile(t, "failed.eml"), "Hello Ada\n", strings.Repeat(strings.Repeat("x", 900)+"\n", 400))
	t.Run("bytes", func(t *testing.T) {
		p := newPolled(t, &pop3test.Server{})
		p.Mailbox.Bytes = 2 << 20
		for range 6 {
			p.box.Add(large)
		}
		p.round(3, 3) // each is over a sixth of the bytes, less than a quarter
		p.round(6, 0)
	})
	t.Run("time", func(t *testing.T) {
		p := newPolled(t, &pop3test.Server{})
		for i := range 5 {
			p.box.Add(numbered(t, i))
		}
		p.apply = func(Report) (bool, error) { p.after(4 * time.Minute); return true, nil }
		p.round(2, 3)
		p.round(4, 1)
		p.round(5, 0)
	})
	// One message that is over the limit costs the round, but not the others.
	t.Run("one too large", func(t *testing.T) {
		p := newPolled(t, &pop3test.Server{})
		p.Mailbox.Bytes = 300 << 10
		p.box.Add(numbered(t, 1))
		p.box.Add(large)
		p.box.Add(numbered(t, 2))
		for range 3 {
			if err := p.Round(t.Context()); err == nil || len(p.applied) != 1 {
				t.Fatal(err, len(p.applied))
			}
		}
		p.round(2, 1)
	})
}

// A server that keeps what it was told to delete doesn't hide newer reports.
func TestPollServerKeepsMail(t *testing.T) {
	p := newPolled(t, &pop3test.Server{DropQuit: true})
	p.Limits = Limits{Reads: 5, Settled: 2}
	for i := range 12 {
		p.box.Add(numbered(t, i))
	}
	for _, applied := range []int{5, 10, 12, 12} {
		if err := p.Round(t.Context()); err == nil || len(p.applied) != applied {
			t.Fatalf("%v, %d applied, want %d", err, len(p.applied), applied)
		}
	}
	p.after(time.Hour)
	if err := p.Round(t.Context()); err == nil || !strings.HasSuffix(p.logs[len(p.logs)-1], "; 12 were deleted but are still there") {
		t.Fatalf("%v, %q", err, p.logs)
	}
	p.box.Do(func() { p.box.DropQuit = false })
	p.round(12, 10)
}

// A message whose deletion ends the session is put aside after three rounds,
// so that the others can be deleted.
func TestPollBrokenDelete(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	bad := p.box.Add(numbered(t, 1))
	p.box.Add(numbered(t, 2))
	p.box.Do(func() { p.box.BrokenDelete = bad })
	for range 3 {
		if err := p.Round(t.Context()); err == nil {
			t.Fatal("no error")
		}
	}
	p.round(2, 1)
	if !slices.Equal(p.box.UIDs(), []string{bad}) {
		t.Fatal(p.box.UIDs())
	}
	p.box.Do(func() { p.box.BrokenDelete = "" })
	p.after(9*time.Minute).round(2, 1)
	p.after(time.Minute).round(2, 0)
}

// A report that waits for a lock is given up and put aside like one that
// fails, and the round goes on.
func TestPollApplyInTime(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	p.applyMax = 10 * time.Millisecond
	p.box.Add(numbered(t, 1))
	begin, blocked := p.Begin, true
	p.Begin = func(ctx context.Context, now time.Time) (Apply, func(), bool, error) {
		apply, end, ok, err := begin(ctx, now)
		first := true
		return func(ctx context.Context, r Report, now time.Time) (bool, error) {
			if first && blocked {
				first = false
				<-ctx.Done()
				return false, ctx.Err()
			}
			return apply(ctx, r, now)
		}, end, ok, err
	}
	p.box.Add(numbered(t, 2))
	p.round(1, 1)
	p.round(1, 1)
	p.round(1, 1)
	blocked = false
	p.after(9*time.Minute).round(1, 1)
	p.after(time.Minute).round(2, 0)
}
