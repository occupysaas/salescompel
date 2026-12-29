package openapi

import "context"

// Slot is one of the YAML decode slots (yamlSlots), taken before the
// decodes that use it. A caller that decodes while it holds a lock that
// other work waits for takes its slot before the lock, so it never waits
// for one under the lock: the conversion of stored External Service
// registrations does, under the catalog lock that every records
// transaction of every tenant takes. Options.Slot hands it to Convert, and
// a decode with a held slot takes no other one. One goroutine uses a Slot
// at a time.
type Slot struct {
	slots    chan struct{}
	released bool
}

// TakeSlot takes a free decode slot, or waits for one until ctx ends. A
// free slot is taken even when ctx has already ended.
func TakeSlot(ctx context.Context) (*Slot, error) {
	return takeSlot(ctx, yamlSlots)
}

func takeSlot(ctx context.Context, slots chan struct{}) (*Slot, error) {
	select {
	case slots <- struct{}{}:
		return &Slot{slots: slots}, nil
	default:
	}
	select {
	case slots <- struct{}{}:
		return &Slot{slots: slots}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Release gives the slot back. A second call, or one on nil, does nothing;
// a decode after Release takes a slot of its own.
func (s *Slot) Release() {
	if s == nil || s.released {
		return
	}
	s.released = true
	<-s.slots
}

// holds reports whether s is a slot of slots that is not released yet.
func (s *Slot) holds(slots chan struct{}) bool {
	return s != nil && !s.released && s.slots == slots
}
