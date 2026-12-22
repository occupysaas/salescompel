package bounce

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"runtime/debug"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/mail/pop3"
)

const (
	pollEvery = time.Minute
	pollMax   = 15 * time.Minute // the longest wait after failures
	roundMax  = 15 * time.Minute // of one round, a hang guard
	roundStop = roundMax / 2     // no more messages after this, so that QUIT is reached
	// tokenWait is how long a report may be ahead of its token: a direct send
	// commits it only after the relay took the message (D80-13).
	tokenWait = 10 * time.Minute
	applyMax  = time.Minute // of storing one report, which may wait for a lock
	bodyLines = 4000        // of a message that is read; maxReport cuts it as well
	maxFails  = 3           // rounds in a row before a message is put aside
	// inUseWarn is how long another client may hold the mailbox before the log
	// says so, at most once an hour.
	inUseWarn = 15 * time.Minute
)

// Limits are the budgets of one round; 0 takes the default.
type Limits struct {
	Headers int // messages whose header is read, 2,000
	Reads   int // messages to a return address that are read, 200
	Aside   int // messages put aside that are read again, 50
	Settled int // messages settled in an earlier round that are still there, 200
	Mailbox int // messages in a mailbox that is still polled, 100,000
}

func (l Limits) orDefault() Limits {
	return Limits{cmp.Or(l.Headers, 2000), cmp.Or(l.Reads, 200), cmp.Or(l.Aside, 50), cmp.Or(l.Settled, 200), cmp.Or(l.Mailbox, 100_000)}
}

// Apply stores a report. known is false when no organization has its key or
// token; after an error the report is tried again.
type Apply func(ctx context.Context, r Report, now time.Time) (known bool, err error)

// Poller reads the bounce mailbox (D80-13). Only mail to a return address is
// ever deleted, on every final result, so that it can't hide newer reports.
// What it remembers about the other messages is lost with a restart.
type Poller struct {
	Mailbox *pop3.Server
	Base    Base
	// Begin starts a round if no other process polls; end ends it.
	Begin  func(ctx context.Context, now time.Time) (apply Apply, end func(), ok bool, err error)
	Limits Limits
	Now    func() time.Time                                 // nil is time.Now
	Sleep  func(ctx context.Context, d time.Duration) error // nil waits
	Log    func(string)                                     // nil is the standard log

	applyMax time.Duration // 0 is the constant

	known  map[string]*known
	logged time.Time

	inUseSince  time.Time // of the rounds in a row that found the mailbox locked
	inUseLogged time.Time // when that was last logged
}

// known is what is remembered about a message by its UID.
type known struct {
	first   time.Time // when it was first looked at
	foreign bool      // not to a return address: never read again
	tag     string    // the return address it is to
	done    bool      // settled, but only QUIT deletes it
	stays   bool      // done in an earlier round and still there
	fails   int       // in a row
	steps   int       // times it was put aside after failures
	next    time.Time // when a message put aside is due, else zero
}

// asideWaits are the waits of a message that keeps failing, the last one for
// good.
var asideWaits = []time.Duration{10 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour}

func (k *known) putAside(now time.Time) {
	k.next = now.Add(asideWaits[min(k.steps, len(asideWaits)-1)])
	k.steps++
}

// failed counts a failure and puts the message aside after the last one.
func (k *known) failed(now time.Time) {
	if k.fails++; k.fails >= maxFails {
		k.putAside(now)
	}
}

func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Poller) log(format string, args ...any) {
	line := "bounce mailbox: " + fmt.Sprintf(format, args...)
	if p.Log != nil {
		p.Log(line)
		return
	}
	log.Print(line)
}

// Run polls until ctx ends: every minute, and after failures in a row after
// 1, 2, 4, 8 and then 15 minutes.
func (p *Poller) Run(ctx context.Context) error {
	sleep := p.Sleep
	if sleep == nil {
		sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
	for failures := 0; ; {
		wait := pollEvery
		if err := p.guarded(ctx); err != nil && ctx.Err() == nil {
			p.log("%s", Category(err))
			wait = min(pollEvery<<min(failures, 10), pollMax)
			failures++
		} else {
			failures = 0
		}
		if err := sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func (p *Poller) guarded(ctx context.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			// The value may hold text of a message; the stack doesn't.
			log.Printf("bounce mailbox: panic of type %T\n%s", r, debug.Stack())
			err = pollError(fmt.Sprintf("panic of type %T", r))
		}
	}()
	return p.Round(ctx)
}

// pollError is an error whose text can be logged.
type pollError string

func (e pollError) Error() string { return string(e) }

// Category is what the log says about err. An unknown error could hold text
// of a report, an address or a value from the database.
func Category(err error) string {
	var known pollError
	var db *pgconn.PgError
	switch {
	case errors.As(err, &known):
		return known.Error()
	case errors.As(err, &db):
		return "database error " + db.Code
	}
	return fmt.Sprintf("error of type %T", err)
}

// Round reads the mailbox once. It does nothing while another process polls
// or another client has locked the mailbox.
func (p *Poller) Round(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, roundMax)
	defer cancel()
	apply, end, ok, err := p.Begin(ctx, p.now())
	if err != nil || !ok {
		return err
	}
	defer end()
	conn, err := p.Mailbox.Dial(ctx)
	if errors.Is(err, pop3.ErrInUse) {
		p.inUse()
		return nil
	}
	if err != nil {
		return pollError(err.Error())
	}
	defer conn.Close()
	p.inUseSince, p.inUseLogged = time.Time{}, time.Time{}
	r := round{Poller: p, conn: conn, apply: apply, limits: p.Limits.orDefault()}
	err = r.run(ctx)
	if r.lastErr != nil {
		p.log("%d messages could not be processed and stay: %s", r.failures, Category(r.lastErr))
	}
	p.count()
	return err
}

// inUse notes a round that found the mailbox locked by another client. Once
// that has lasted inUseWarn, it logs a fixed line at most once an hour: never
// the server's text, the address or the password.
func (p *Poller) inUse() {
	now := p.now()
	if p.inUseSince.IsZero() {
		p.inUseSince = now
	}
	if now.Sub(p.inUseSince) < inUseWarn || !p.inUseLogged.IsZero() && now.Before(p.inUseLogged.Add(time.Hour)) {
		return
	}
	p.inUseLogged = now
	p.log("locked by another client")
}

// count logs at most once an hour how many messages stay.
func (p *Poller) count() {
	now := p.now()
	foreign, aside, stay := 0, 0, 0
	for _, k := range p.known {
		switch {
		case k.done && k.stays:
			stay++
		case k.done:
		case k.foreign:
			foreign++
		case !k.next.IsZero():
			aside++
		}
	}
	if foreign+aside+stay == 0 || !p.logged.IsZero() && now.Before(p.logged.Add(time.Hour)) {
		return
	}
	p.logged = now
	p.log("%d messages are not to a return address and are never deleted; %d are put aside; %d were deleted but are still there", foreign, aside, stay)
}

type round struct {
	*Poller
	conn     *pop3.Conn
	apply    Apply
	limits   Limits
	reads    int       // messages read in full
	start    time.Time // of reading messages
	bytes    int64     // left at the start
	failures int
	lastErr  error
}

func (r *round) run(ctx context.Context) error {
	count, err := r.conn.Count()
	if err != nil {
		return pollError(err.Error())
	}
	if count > r.limits.Mailbox {
		return pollError(fmt.Sprintf("%d messages are too many to read; delete the ones you don't need", count))
	}
	messages, err := r.conn.List(count)
	if err != nil {
		return pollError(err.Error())
	}
	aside, settled := r.remember(messages)
	r.start, r.bytes = r.now(), r.conn.Left()
	headers := 0
	for _, m := range messages {
		k := r.known[m.UID]
		if k != nil && (k.foreign || k.done || !k.next.IsZero()) {
			continue
		}
		if headers >= r.limits.Headers || r.reads >= r.limits.Reads || r.spent() {
			break
		}
		headers++
		if k == nil {
			k = &known{first: r.now()}
			r.known[m.UID] = k
		}
		if err := r.message(ctx, m, k); err != nil {
			return err
		}
	}
	// The settled ones come last: a server that keeps them, or a session that
	// ended without QUIT, must not hide newer reports.
	for _, m := range slices.Concat(aside[:min(len(aside), r.limits.Aside)], settled[:min(len(settled), r.limits.Settled)]) {
		if r.spent() {
			break
		}
		if err := r.message(ctx, m, r.known[m.UID]); err != nil {
			return err
		}
	}
	if err := r.conn.Quit(); err != nil {
		return pollError(err.Error())
	}
	return nil
}

// spent reports whether half of the round's time or bytes are used. The rest
// is for the message in hand and QUIT, without which nothing is deleted.
func (r *round) spent() bool {
	return r.now().Sub(r.start) >= roundStop || r.conn.Left() < r.bytes/2
}

// remember forgets the messages that are gone and returns those put aside
// that are due, longest due first, and those settled earlier, oldest first.
func (r *round) remember(messages []pop3.Message) (due, settled []pop3.Message) {
	now, kept := r.now(), make(map[string]*known, len(messages))
	for _, m := range messages {
		k := r.known[m.UID]
		if k == nil {
			continue
		}
		if k.done {
			k.stays = true
			if !k.next.After(now) { // also when it was never put aside
				settled = append(settled, m)
			}
		} else if kept[m.UID] == nil && !k.foreign && !k.next.IsZero() && !k.next.After(now) {
			due = append(due, m)
		}
		kept[m.UID] = k
	}
	r.known = kept
	slices.SortStableFunc(due, func(a, b pop3.Message) int { return kept[a.UID].next.Compare(kept[b.UID].next) })
	return due, settled
}

// message handles one message. It returns an error only when the round can't
// go on; other failures are counted for the message.
func (r *round) message(ctx context.Context, m pop3.Message, k *known) error {
	err := r.settle(ctx, m, k)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return pollError("stopped or timed out")
	}
	k.failed(r.now())
	if r.conn.Broken() {
		// The server or this message ended the session. Nothing was deleted.
		return pollError(Category(err))
	}
	r.failures++
	r.lastErr = err
	return nil
}

func (r *round) settle(ctx context.Context, m pop3.Message, k *known) (err error) {
	defer func() {
		if v := recover(); v != nil {
			r.Poller.log("panic of type %T; the message is put aside", v)
			k.putAside(r.now())
			err = nil
		}
	}()
	// The header is checked in every session: what is deleted must be to a
	// return address now, whatever its UID stood for before.
	text, err := r.read(m, 0, maxHeader)
	if err != nil {
		return err
	}
	tag := ""
	if h, err := mail.ReadMessage(bufio.NewReader(bytes.NewReader(text))); err == nil {
		key, token, _ := r.Base.recipient(h.Header)
		tag = key + token
	}
	if tag != k.tag {
		// A new message, or a server that gave the UID of a deleted one to
		// another: nothing that is remembered belongs to this one.
		*k = known{first: r.now(), tag: tag}
	}
	if tag == "" {
		k.foreign, k.next = true, time.Time{}
		return nil
	}
	if !k.done {
		if err := r.store(ctx, m, k, text); err != nil || !k.done {
			return err
		}
	}
	if err := r.conn.Delete(m.Number); err != nil {
		return pollError("deleting a message: " + err.Error())
	}
	k.fails, k.next = 0, time.Time{}
	return nil
}

// store applies the message, whose header or whole text is text, and marks it
// done unless it has to be looked at again.
func (r *round) store(ctx context.Context, m pop3.Message, k *known, text []byte) (err error) {
	// A server without TOP has already given the whole message.
	if r.conn.HasTop() {
		if text, err = r.read(m, bodyLines, maxReport); err != nil {
			return err
		}
	}
	report, err := ParseReport(bytes.NewReader(text), r.Base)
	if err == nil && report.Kind != None {
		now := r.now()
		known, err := r.applyInTime(ctx, report, now)
		if err != nil {
			return err
		}
		if !known && now.Before(k.first.Add(tokenWait)) {
			k.fails, k.next = 0, k.first.Add(tokenWait)
			return nil
		}
	}
	// Everything else is final, also what isn't a report or can't be read.
	k.done, k.fails, k.next = true, 0, time.Time{}
	return nil
}

// applyInTime stores a report. One that waits too long for a lock fails like
// any other, so that it is put aside and doesn't use up every round.
func (r *round) applyInTime(ctx context.Context, report Report, now time.Time) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.applyMax, applyMax))
	defer cancel()
	return r.apply(ctx, report, now)
}

// read reads the header and the first lines of m, or all of it from a server
// without TOP. Both count as reading it in full, except for a header alone.
func (r *round) read(m pop3.Message, lines, limit int) (text []byte, err error) {
	if r.conn.HasTop() {
		if lines > 0 {
			r.reads++
		}
		text, err = r.conn.Top(m.Number, lines, limit)
	}
	if !r.conn.HasTop() {
		r.reads++
		text, err = r.conn.Retrieve(m.Number, maxReport)
	}
	if err != nil {
		return nil, pollError("reading a message: " + err.Error())
	}
	return text, nil
}
