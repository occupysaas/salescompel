package bulk

import (
	"hash/maphash"
	"slices"
)

// keySet finds the keys that appear more than once in an upload without
// keeping their text: a 63-bit hash for each distinct key, and the lowest bit
// for "seen again". The seed is random, so no upload can be built to collide;
// by chance two of 20 million keys share a hash about once in 50,000 uploads,
// and then both count as repeated. Keys are spread over buckets by the
// hash's top byte. A bucket is sorted and stripped of repeats each time it
// has grown by a quarter, so the set needs about ten bytes a distinct key.
type keySet struct {
	seed    maphash.Seed
	buckets [256][]uint64
	compact [256]int // the length at which the bucket is compacted next
}

const minBucket = 1024

func newKeySet() *keySet { return &keySet{seed: maphash.MakeSeed()} }

func (s *keySet) add(key string) {
	h := maphash.String(s.seed, key)
	i := h >> 56
	s.buckets[i] = append(s.buckets[i], h&^1)
	if len(s.buckets[i]) >= max(s.compact[i], minBucket) {
		b := mergeRepeats(s.buckets[i])
		s.buckets[i], s.compact[i] = b, len(b)+len(b)/4+minBucket
	}
}

// mergeRepeats sorts b and leaves one entry for each hash, marked when it was
// there more than once. It works in place.
func mergeRepeats(b []uint64) []uint64 {
	slices.Sort(b)
	out := b[:0]
	for _, h := range b {
		if n := len(out); n > 0 && out[n-1]|1 == h|1 {
			out[n-1] |= 1
		} else {
			out = append(out, h)
		}
	}
	return out
}

// finish drops the keys that appeared once. repeated may be asked after it.
func (s *keySet) finish() {
	for i, b := range s.buckets {
		b = slices.DeleteFunc(mergeRepeats(b), func(h uint64) bool { return h&1 == 0 })
		s.buckets[i] = slices.Clone(b)
	}
}

// repeated reports whether key was added more than once. A nil set has none.
func (s *keySet) repeated(key string) bool {
	if s == nil {
		return false
	}
	h := maphash.String(s.seed, key)
	_, ok := slices.BinarySearch(s.buckets[h>>56], h|1)
	return ok
}
