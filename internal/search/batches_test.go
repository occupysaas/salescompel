package search

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestRankStreamContinuesBeyondHiddenBatches(t *testing.T) {
	var offsets []int
	offset := 0
	stream := &rankStream{left: 2, skip: 1,
		fetch: func() ([]rankedMatch, error) {
			offsets = append(offsets, offset)
			out := []rankedMatch{}
			for i := offset + 1; i <= offset+rankBatchSize && i <= 1504; i++ {
				out = append(out, rankedMatch{id: fmt.Sprint(i), rank: 1})
			}
			offset += len(out)
			return out, nil
		},
		load: func(batch []rankedMatch) (map[string]map[string]any, error) {
			out := map[string]map[string]any{}
			for _, m := range batch {
				if m.id == "1502" || m.id == "1503" || m.id == "1504" {
					out[m.id] = map[string]any{"Id": m.id}
				}
			}
			return out, nil
		},
	}
	rows, e := collectStreams([]resultStream{stream}, false, 2)
	if e != nil {
		t.Fatal(e)
	}
	got := []any{}
	for _, r := range rows {
		got = append(got, r["Id"])
	}
	if !reflect.DeepEqual(got, []any{"1503", "1504"}) || !reflect.DeepEqual(offsets, []int{0, 500, 1000, 1500}) {
		t.Fatal(got, offsets)
	}
}

type testStream struct {
	rows  []rankedRecord
	calls int
}

func (s *testStream) next() (*rankedRecord, error) {
	s.calls++
	if len(s.rows) == 0 {
		return nil, nil
	}
	r := s.rows[0]
	s.rows = s.rows[1:]
	return &r, nil
}
func TestRankAcrossObjectsMergesAndRefillsTheWinningStream(t *testing.T) {
	row := func(id string, score float64) rankedRecord {
		return rankedRecord{row: map[string]any{"Id": id}, match: rankedMatch{id: id, rank: score}}
	}
	a := &testStream{rows: []rankedRecord{row("a", 9), row("b", 8), row("c", 7)}}
	b := &testStream{rows: []rankedRecord{row("d", 10), row("e", 1)}}
	rows, e := collectStreams([]resultStream{a, b}, true, 4)
	if e != nil {
		t.Fatal(e)
	}
	got := []any{}
	for _, r := range rows {
		got = append(got, r["Id"])
	}
	if !reflect.DeepEqual(got, []any{"d", "a", "b", "c"}) {
		t.Fatal(got)
	}
	if a.calls != 3 || b.calls != 2 {
		t.Fatal("refill only the winning object and do not fetch past overall limit", a.calls, b.calls)
	}
}

func TestRankMergeUsesModifiedThenByteID(t *testing.T) {
	newer := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	older := newer.Add(-time.Hour)
	row := func(id string, score float64, modified time.Time) rankedRecord {
		return rankedRecord{row: map[string]any{"Id": id}, match: rankedMatch{id: id, rank: score, modified: modified}}
	}
	a := &testStream{rows: []rankedRecord{row("a", 1, newer), row("z", 1, older)}}
	b := &testStream{rows: []rankedRecord{row("B", 1, newer)}}
	c := &testStream{rows: []rankedRecord{row("x", 2, time.Time{})}}
	rows, e := collectStreams([]resultStream{a, b, c}, true, 4)
	if e != nil {
		t.Fatal(e)
	}
	got := []any{}
	for _, r := range rows {
		got = append(got, r["Id"])
	}
	if !reflect.DeepEqual(got, []any{"x", "B", "a", "z"}) {
		t.Fatal(got)
	}
}
