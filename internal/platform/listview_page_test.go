package platform

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"salescompel/internal/listviews"
)

// pageIDs runs one listViewRows page of the view id (or, when id is empty, of
// the caller's Recent built-in) as user and returns the row ids and whether it
// reported another row.
func pageIDs(t *testing.T, f writeFixture, user, id string, limit, offset int, probe bool) ([]string, bool) {
	t.Helper()
	ctx := context.Background()
	var ids []string
	var more bool
	e := as(t, f, user, func(s *Store, p Principal) error {
		o, e := p.Catalog.Object("Account")
		if e != nil {
			return e
		}
		if id == "" {
			views, e := listviews.List(ctx, s.tx, p, o.Name)
			if e != nil {
				return e
			}
			for _, v := range views {
				if v.Builtin == "Recent" {
					id = v.ID
				}
			}
		}
		v, e := listviews.Get(ctx, s.tx, p, o.Name, id)
		if e != nil {
			return e
		}
		v, _, ast, e := prepareListView(p, o, v, nil)
		if e != nil {
			return e
		}
		rows, m, e := listViewRows(ctx, s, p, v, ast, limit, offset, probe)
		if e != nil {
			return e
		}
		ids, more = []string{}, m
		for _, row := range rows {
			ids = append(ids, row["Id"].(string))
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	return ids, more
}

func TestListViewRowsProbe(t *testing.T) {
	f := newWriteFixture(t)
	// The fixture holds one Account; five more make six rows, three pages of two.
	for i := range 5 {
		mustCreate(t, f, f.user, "Account", map[string]any{"Name": fmt.Sprintf("Probe %d", i)})
	}
	view := lvCreate(t, f.readFixture, "Account", "Everyone")
	t.Run("pages", func(t *testing.T) {
		seen := map[string]bool{}
		for _, c := range []struct {
			offset, rows int
			more         bool
		}{{0, 2, true}, {2, 2, true}, {4, 2, false}, {6, 0, false}} {
			ids, more := pageIDs(t, f, f.user, view, 2, c.offset, true)
			if len(ids) != c.rows || more != c.more {
				t.Fatalf("offset %d: %v more=%v", c.offset, ids, more)
			}
			for _, id := range ids {
				if seen[id] {
					t.Fatalf("offset %d repeats %s", c.offset, id)
				}
				seen[id] = true
			}
			// Without the probe the rows are REST's, and nothing is reported.
			plain, more := pageIDs(t, f, f.user, view, 2, c.offset, false)
			if !reflect.DeepEqual(plain, ids) || more {
				t.Fatalf("offset %d: probe %v, plain %v more=%v", c.offset, ids, plain, more)
			}
			out := lvRequest(t, f.readFixture, "GET", fmt.Sprintf("sobjects/Account/listviews/%s/results?limit=2&offset=%d", view, c.offset), nil, 200).(map[string]any)
			if rest := listViewIDs(out); !reflect.DeepEqual(rest, ids) {
				t.Fatalf("offset %d: REST %v, rows %v", c.offset, rest, ids)
			}
		}
		if len(seen) != 6 {
			t.Fatal(seen)
		}
	})
	t.Run("recent skips hidden records", func(t *testing.T) {
		user := f.newUser("probe-recent", "Standard User")
		setOWD(t, f, "Account", "None")
		older := mustCreate(t, f, user.user, "Account", map[string]any{"Name": "Recent older"})
		hidden := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Recent hidden"})
		newest := mustCreate(t, f, user.user, "Account", map[string]any{"Name": "Recent newest"})
		var objectID string
		if e := f.s.pool.QueryRow(context.Background(), `SELECT id FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account'`, f.tenant).Scan(&objectID); e != nil {
			t.Fatal(e)
		}
		for i, record := range []string{older, hidden, newest} {
			_, e := f.s.pool.Exec(context.Background(), `INSERT INTO sc_ui.recent_views(tenant_id,user_id,object_id,record_id,viewed_at) VALUES($1,$2,$3,$4,$5)
				ON CONFLICT ON CONSTRAINT recent_views_pkey DO UPDATE SET viewed_at=excluded.viewed_at`, f.tenant, user.user, objectID, record, time.Date(2026, 12, 28, 0, i, 0, 0, time.UTC))
			if e != nil {
				t.Fatal(e)
			}
		}
		for _, c := range []struct {
			offset int
			ids    []string
			more   bool
		}{{0, []string{newest}, true}, {1, []string{older}, false}, {2, []string{}, false}} {
			ids, more := pageIDs(t, f, user.user, "", 1, c.offset, true)
			if !reflect.DeepEqual(ids, c.ids) || more != c.more {
				t.Fatalf("offset %d: %v more=%v", c.offset, ids, more)
			}
		}
		ids, more := pageIDs(t, f, user.user, "", 2, 0, true)
		if !reflect.DeepEqual(ids, []string{newest, older}) || more {
			t.Fatal(ids, more)
		}
	})
}

func TestPageHasMore(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rows, total, limit int
		want               bool
	}{
		{3, 3, 2, true},
		{2, 2, 2, false},
		{0, 0, 0, false},
		{0, 1, 0, true},
		// The engine returns one batch of 2,000 rows for LIMIT 2001; only
		// the count shows the row after the page.
		{2000, 2001, 2000, true},
		{2000, 2000, 2000, false},
	} {
		if got := pageHasMore(c.rows, c.total, c.limit); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestListViewRowsBounds(t *testing.T) {
	t.Parallel()
	// Out of range fails closed before anything is read: no store, view or
	// tree is touched.
	for _, c := range [][2]int{{-1, 0}, {0, -1}, {2001, 0}, {0, 2001}, {int(^uint(0) >> 1), 0}} {
		rows, more, e := listViewRows(context.Background(), nil, Principal{}, listviews.View{Builtin: "Recent"}, nil, c[0], c[1], true)
		if e == nil || rows != nil || more || e.Error() != invalid("NUMBER_OUTSIDE_VALID_RANGE", "List view page out of range").Error() {
			t.Fatalf("%v: %v %v %v", c, rows, more, e)
		}
	}
}
