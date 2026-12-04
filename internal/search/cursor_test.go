package search

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// A connection double rejects overlapping result sets, just like pgx does.
type cursorDB struct {
	statements []string
	active     bool
	fetchError bool
	rows       *cursorRows
}

func (d *cursorDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if ctx.Err() != nil {
		return pgconn.CommandTag{}, ctx.Err()
	}
	if d.active {
		return pgconn.CommandTag{}, errors.New("connection busy")
	}
	d.statements = append(d.statements, sql)
	if strings.HasPrefix(sql, "DECLARE") && (len(args) != 1 || args[0] != "bound") {
		return pgconn.CommandTag{}, errors.New("lost parameters")
	}
	return pgconn.CommandTag{}, nil
}
func (d *cursorDB) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	if d.active {
		return nil, errors.New("connection busy")
	}
	d.statements = append(d.statements, sql)
	if d.fetchError {
		return nil, errors.New("fetch failed")
	}
	d.active = true
	d.rows = &cursorRows{db: d}
	return d.rows, nil
}

type cursorRows struct {
	pgx.Rows
	db *cursorDB
	at int
}

func (r *cursorRows) Next() bool { r.at++; return r.at <= rankBatchSize }
func (r *cursorRows) Close()     { r.db.active = false }
func (r *cursorRows) Err() error { return nil }
func (r *cursorRows) Scan(dst ...any) error {
	*dst[0].(*string) = fmt.Sprint(r.at)
	*dst[1].(*float64) = 1
	*dst[2].(**time.Time) = nil
	return nil
}
func TestRankCursorDeclaresOnceAndInterleavesClosedFetches(t *testing.T) {
	d := &cursorDB{}
	a := newRankCursor(context.Background(), d, "SELECT ranked", []any{"bound"})
	b := newRankCursor(context.Background(), d, "SELECT ranked", []any{"bound"})
	for _, c := range []*rankCursor{a, b, a, b, a} {
		rows, err := c.fetch()
		if err != nil || len(rows) != rankBatchSize || d.active {
			t.Fatal(rows, err, d.active)
		}
	}
	if err := a.close(); err != nil {
		t.Fatal(err)
	}
	if err := b.close(); err != nil {
		t.Fatal(err)
	}
	var declarations, fetches, closes int
	names := map[string]bool{}
	for _, sql := range d.statements {
		switch {
		case strings.HasPrefix(sql, "DECLARE "):
			declarations++
			name := strings.Fields(sql)[1]
			if names[name] || !strings.HasPrefix(name, `"sc_search_`) {
				t.Fatal("unsafe or reused name", sql)
			}
			names[name] = true
			if !strings.Contains(sql, " NO SCROLL CURSOR FOR SELECT ranked") {
				t.Fatal(sql)
			}
		case strings.HasPrefix(sql, "FETCH 500 FROM "):
			fetches++
		case strings.HasPrefix(sql, "CLOSE "):
			closes++
		default:
			t.Fatal("rank query reran outside DECLARE", sql)
		}
	}
	if declarations != 2 || fetches != 5 || closes != 2 {
		t.Fatal(d.statements)
	}
}
func TestRankCursorClosesAfterFetchErrorAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	d := &cursorDB{fetchError: true}
	c := newRankCursor(ctx, d, "SELECT ranked", []any{"bound"})
	if _, err := c.fetch(); err == nil {
		t.Fatal("expected fetch error")
	}
	cancel()
	if err := c.close(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(d.statements[len(d.statements)-1], "CLOSE ") {
		t.Fatal(d.statements)
	}
	count := len(d.statements)
	if err := c.close(); err != nil || len(d.statements) != count {
		t.Fatal("close must be idempotent", err)
	}
}
