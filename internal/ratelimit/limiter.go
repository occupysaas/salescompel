// Package ratelimit holds token buckets for short-window throttles. The
// buckets live in this process only; allowances that several processes share
// are counted in the database.
package ratelimit

import (
	"container/list"
	"math"
	"sync"
	"time"
)

// Limiter keeps one token bucket per key. A nil Limiter allows everything.
//
// At most maxKeys buckets are kept. A new key at the cap drops the least
// recently used bucket, so memory stays bounded whatever callers send; the
// price is that a dropped key starts again with a full bucket.
type Limiter struct {
	interval time.Duration // the time that earns one token
	slack    time.Duration // how far fullAt may lie ahead and still allow a call
	maxKeys  int
	now      func() time.Time

	mu     sync.Mutex
	latest time.Time // the clock never runs backwards past this
	byKey  map[string]*list.Element
	recent *list.List // of *bucket, most recently used first
}

// bucket stores the moment at which it is full again instead of a token
// count: whole nanoseconds, so nothing is lost to rounding between calls.
type bucket struct {
	key    string
	fullAt time.Time
}

// New returns a limiter whose buckets hold burst tokens, start full and earn
// perSecond tokens per second. It panics on values that cannot limit: a
// caller that wants no limit uses a nil Limiter.
func New(perSecond float64, burst, maxKeys int, now func() time.Time) *Limiter {
	interval := math.Round(float64(time.Second) / perSecond)
	// Written so that NaN fails as well. The upper bound keeps every sum
	// below far from the range of time.Duration.
	if !(perSecond > 0 && interval >= 1 && burst >= 1 && interval*float64(burst) <= math.MaxInt64/4) {
		panic("ratelimit: rate and burst must be positive and within range")
	}
	if maxKeys < 1 || now == nil {
		panic("ratelimit: a key cap and a clock are required")
	}
	return &Limiter{
		interval: time.Duration(interval),
		slack:    time.Duration(interval) * time.Duration(burst-1),
		maxKeys:  maxKeys,
		now:      now,
		byKey:    map[string]*list.Element{},
		recent:   list.New(),
	}
}

// Allow takes one token from the key's bucket. When there is none it takes
// nothing and returns how long until one exists, rounded up to a whole
// second.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	if l == nil {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Before(l.latest) {
		now = l.latest
	}
	l.latest = now

	b := l.bucket(key, now)
	if b.fullAt.Before(now) {
		b.fullAt = now
	}
	if wait := b.fullAt.Sub(now) - l.slack; wait > 0 {
		return false, (wait + time.Second - 1) / time.Second * time.Second
	}
	b.fullAt = b.fullAt.Add(l.interval)
	return true, 0
}

// bucket finds the key's bucket or starts a full one, and marks it as used.
func (l *Limiter) bucket(key string, now time.Time) *bucket {
	if e, ok := l.byKey[key]; ok {
		l.recent.MoveToFront(e)
		return e.Value.(*bucket)
	}
	if l.recent.Len() >= l.maxKeys {
		oldest := l.recent.Back()
		l.recent.Remove(oldest)
		delete(l.byKey, oldest.Value.(*bucket).key)
	}
	b := &bucket{key: key, fullAt: now}
	l.byKey[key] = l.recent.PushFront(b)
	return b
}

// size is the number of buckets kept.
func (l *Limiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.byKey) != l.recent.Len() {
		panic("ratelimit: map and list disagree")
	}
	return l.recent.Len()
}
