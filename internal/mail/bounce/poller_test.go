package bounce

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mail/pop3"
	"salescompel/internal/mail/pop3/pop3test"
)

const foreignMail = "From: x@example.org\nTo: bounces@example.com\nSubject: secret offer\n\nbuy\n"

// polled is a poller with a clock of its own and a fake store.
type polled struct {
	*Poller
	t       *testing.T
	box     *pop3test.Server
	at      time.Time
	logs    []string
	applied []Report
	// apply answers a report; nil knows every token.
	apply func(r Report) (bool, error)
}

func newPolled(t *testing.T, box *pop3test.Server) *polled {
	t.Helper()
	box.Start(t)
	server, err := pop3.Parse(box.URL(), pop3test.Password)
	if err != nil {
		t.Fatal(err)
	}
	p := &polled{t: t, box: box, at: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)}
	p.Poller = &Poller{
		Mailbox: server, Base: mustBase(t, "bounces@example.com"), Now: func() time.Time { return p.at },
		Log: func(line string) { p.logs = append(p.logs, line) },
		Begin: func(context.Context, time.Time) (Apply, func(), bool, error) {
			return func(_ context.Context, r Report, _ time.Time) (bool, error) {
				known, err := true, error(nil)
				if p.apply != nil {
					known, err = p.apply(r)
				}
				if known && err == nil {
					p.applied = append(p.applied, r)
				}
				return known, err
			}, func() {}, true, nil
		},
	}
	return p
}

// round runs one round and checks how many reports were applied so far and
// how many messages are left.
func (p *polled) round(applied, left int) {
	p.t.Helper()
	if err := p.Round(p.t.Context()); err != nil {
		p.t.Fatal(err)
	}
	if len(p.applied) != applied || len(p.box.UIDs()) != left {
		p.t.Fatalf("%d applied and %d left, want %d and %d; log %q", len(p.applied), len(p.box.UIDs()), applied, left, p.logs)
	}
}

func (p *polled) after(d time.Duration) *polled { p.at = p.at.Add(d); return p }

// numbered is failed.eml with a token of its own.
func numbered(t *testing.T, i int) string {
	t.Helper()
	digits := "abcdefghij"
	own := fmt.Sprintf("%04d", i)
	token := []byte(testToken)
	for j := range own {
		token[j] = digits[own[j]-'0']
	}
	return edit(t, readFile(t, "failed.eml"), testToken, string(token))
}

func TestPollKeepsForeignMail(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	foreign := []string{p.box.Add(foreignMail), p.box.Add("no header at all"), p.box.Add(readFile(t, "token-elsewhere.eml"))}
	p.box.Add(readFile(t, "failed.eml"))
	p.round(1, 3)
	p.round(1, 3)
	for _, uid := range foreign {
		if p.box.Headers(uid) != 1 || p.box.Reads(uid) != 0 {
			t.Errorf("%s: %d headers and %d messages read", uid, p.box.Headers(uid), p.box.Reads(uid))
		}
	}
	if !slices.Equal(p.box.UIDs(), foreign) {
		t.Fatal(p.box.UIDs())
	}
}

func TestPollWithoutTop(t *testing.T) {
	p := newPolled(t, &pop3test.Server{NoTop: true})
	foreign := p.box.Add(foreignMail)
	uid := p.box.Add(readFile(t, "failed.eml"))
	p.Limits.Reads = 1
	p.round(0, 2)
	p.round(1, 1)
	p.round(1, 1)
	if p.box.Reads(foreign) != 1 || p.box.Reads(uid) != 1 {
		t.Fatalf("read %d and %d times", p.box.Reads(foreign), p.box.Reads(uid))
	}
}

func TestPollKeepsOnDatabaseError(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	down := errors.New("no database for ada@example.com")
	p.apply = func(Report) (bool, error) { return false, down }
	uid := p.box.Add(readFile(t, "failed.eml"))
	p.round(0, 1)
	down = nil
	p.apply = nil
	p.after(time.Minute).round(1, 0)

	// Three rounds in a row put it aside for 10 minutes, then for an hour.
	uid = p.box.Add(readFile(t, "failed.eml"))
	down = errors.New("no database for ada@example.com")
	p.apply = func(Report) (bool, error) { return false, down }
	for range 3 {
		p.after(time.Minute).round(1, 1)
	}
	for _, step := range []struct {
		after time.Duration
		reads int
	}{{9 * time.Minute, 3}, {time.Minute, 4}, {59 * time.Minute, 4}, {time.Minute, 5}, {6*time.Hour - time.Minute, 5}, {time.Minute, 6}, {23 * time.Hour, 6}, {time.Hour, 7}, {24 * time.Hour, 8}} {
		p.after(step.after).round(1, 1)
		if got := p.box.Reads(uid); got != step.reads {
			t.Fatalf("read %d times, want %d", got, step.reads)
		}
	}
	if log := strings.Join(p.logs, "\n"); strings.Contains(log, "ada") || !strings.Contains(log, "1 messages could not be processed and stay: error of type") {
		t.Fatal(log)
	}
	p.apply = nil
	p.after(24*time.Hour).round(2, 0)
}

// A failure in one message doesn't stop the round.
func TestPollFailureGoesOn(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	bad := p.box.Add(numbered(t, 1))
	p.box.Add(numbered(t, 2))
	first := true
	p.apply = func(Report) (bool, error) {
		if first {
			first = false
			return false, errors.New("once")
		}
		return true, nil
	}
	p.round(1, 1)
	if !slices.Equal(p.box.UIDs(), []string{bad}) {
		t.Fatal(p.box.UIDs())
	}
	p.round(2, 0)
}

func TestPollCrashBeforeQuit(t *testing.T) {
	p := newPolled(t, &pop3test.Server{DropQuit: true})
	p.box.Add(readFile(t, "failed.eml"))
	if err := p.Round(t.Context()); err == nil || len(p.applied) != 1 || len(p.box.UIDs()) != 1 {
		t.Fatalf("%v, %d applied, %d left", err, len(p.applied), len(p.box.UIDs()))
	}
	// The next round only deletes it. After a restart it is applied again,
	// which does nothing for a used token.
	restarted := *p.Poller
	restarted.known = nil
	if err := restarted.Round(t.Context()); err == nil || len(p.applied) != 2 {
		t.Fatalf("%v, %d applied", err, len(p.applied))
	}
	p.box.Do(func() { p.box.DropQuit = false })
	p.round(2, 0)
}

// A UID that stands for another message now doesn't get that one deleted.
func TestPollChecksEachSession(t *testing.T) {
	p := newPolled(t, &pop3test.Server{DropQuit: true})
	uid := p.box.Add(readFile(t, "failed.eml"))
	if err := p.Round(t.Context()); err == nil {
		t.Fatal("no error")
	}
	p.box.Do(func() { p.box.DropQuit = false })
	p.box.Replace(uid, foreignMail)
	p.round(1, 1)
	p.round(1, 1)
}

// A server may give the UID of a deleted message to the next one.
func TestPollReusedUID(t *testing.T) {
	p := newPolled(t, &pop3test.Server{DropQuit: true})
	uid := p.box.Add(numbered(t, 1))
	if err := p.Round(t.Context()); err == nil || len(p.applied) != 1 {
		t.Fatal(err)
	}
	p.box.Do(func() { p.box.DropQuit = false })
	p.box.Replace(uid, numbered(t, 2))
	p.round(2, 0)
	if p.applied[0].Token == p.applied[1].Token {
		t.Fatal("the first report twice")
	}
}

func TestPollReportBeforeToken(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	known := false
	p.apply = func(Report) (bool, error) { return known, nil }
	uid := p.box.Add(readFile(t, "failed.eml"))
	p.round(0, 1)
	p.after(9*time.Minute).round(0, 1)
	known = true
	p.after(time.Minute).round(1, 0)
	if p.box.Reads(uid) != 2 {
		t.Fatalf("read %d times", p.box.Reads(uid))
	}

	known = false
	uid = p.box.Add(readFile(t, "failed.eml"))
	for range 10 {
		p.round(1, 1)
		p.after(time.Minute)
	}
	p.round(1, 0)
	if p.box.Reads(uid) != 2 {
		t.Fatalf("read %d times", p.box.Reads(uid))
	}
}

func TestPollForeignCount(t *testing.T) {
	p := newPolled(t, &pop3test.Server{})
	for range 3 {
		p.box.Add(foreignMail)
	}
	for range 121 {
		p.round(0, 3)
		p.after(time.Minute)
	}
	want := "bounce mailbox: 3 messages are not to a return address and are never deleted; 0 are put aside; 0 were deleted but are still there"
	if !slices.Equal(p.logs, []string{want, want, want}) {
		t.Fatalf("%q", p.logs)
	}
	p.Limits.Mailbox = 5
	for range 3 {
		p.box.Add(foreignMail)
	}
	if err := p.Round(t.Context()); err == nil || !strings.Contains(Category(err), "6 messages are too many") {
		t.Fatal(err)
	}
}

func TestPollSkips(t *testing.T) {
	p := newPolled(t, &pop3test.Server{InUse: true})
	p.box.Add(readFile(t, "failed.eml"))
	p.round(0, 1)
	p.box.Do(func() { p.box.InUse = false })
	begin := p.Begin
	p.Begin = func(context.Context, time.Time) (Apply, func(), bool, error) { return nil, nil, false, nil }
	p.round(0, 1)
	p.Begin = begin
	p.round(1, 0)
}

// A mailbox locked by another client for 15 minutes is logged once an hour,
// in a fixed line; a round that gets in starts the count again.
func TestPollInUseLogged(t *testing.T) {
	p := newPolled(t, &pop3test.Server{InUse: true})
	p.box.Add(readFile(t, "failed.eml"))
	const line = "bounce mailbox: locked by another client"
	logged := func(step string, want int) {
		t.Helper()
		if len(p.logs) != want || slices.ContainsFunc(p.logs, func(l string) bool { return l != line }) {
			t.Fatalf("%s: log %q, want the line %d times", step, p.logs, want)
		}
	}
	for range 15 {
		p.round(0, 1)
		p.after(time.Minute)
	}
	logged("14 minutes locked", 0)
	p.round(0, 1)
	logged("15 minutes locked", 1)
	for range 59 {
		p.after(time.Minute).round(0, 1)
	}
	logged("within the hour", 1)
	p.after(time.Minute).round(0, 1)
	logged("an hour later", 2)

	p.box.Do(func() { p.box.InUse = false })
	p.after(time.Minute).round(1, 0)
	p.box.Do(func() { p.box.InUse = true })
	for range 15 {
		p.after(time.Minute).round(1, 0)
	}
	logged("14 minutes locked again", 2)
	p.after(time.Minute).round(1, 0)
	logged("15 minutes locked again", 3)
	if strings.Contains(strings.Join(p.logs, ""), pop3test.Password) {
		t.Fatal("the password was logged")
	}
}

func TestPollBackoff(t *testing.T) {
	var waits []time.Duration
	results := []error{nil, errors.New("a"), errors.New("b"), errors.New("c"), errors.New("d"), errors.New("e"), errors.New("f"), nil, errors.New("g")}
	i := 0
	var logs []string
	p := &Poller{
		Begin: func(context.Context, time.Time) (Apply, func(), bool, error) {
			err := results[i]
			i++
			if i == 3 {
				panic("ada@example.com")
			}
			return nil, nil, false, err
		},
		Sleep: func(_ context.Context, d time.Duration) error {
			waits = append(waits, d)
			if i == len(results) {
				return context.Canceled
			}
			return nil
		},
		Log: func(line string) { logs = append(logs, line) },
	}
	if err := p.Run(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	m := time.Minute
	if want := []time.Duration{m, m, 2 * m, 4 * m, 8 * m, 15 * m, 15 * m, m, m}; !slices.Equal(waits, want) {
		t.Fatal(waits)
	}
	if len(logs) != 7 || strings.Contains(strings.Join(logs, ""), "ada") {
		t.Fatalf("%q", logs)
	}
}
