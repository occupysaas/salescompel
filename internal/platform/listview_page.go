package platform

import (
	"context"

	"salescompel/internal/listviews"
	soqleng "salescompel/internal/soql"
)

// listViewRows runs one page of a list view that prepareListView returned.
// REST listviews/{id}/results and the UI API list readers share it, so both
// read the same rows.
//
// A view other than Recent pages in SQL with LIMIT and OFFSET on the tree.
// Recent is a bounded set of at most 200 ids: it pages after SOQL security and
// in recency order, so a record the caller can't read never takes a page slot.
//
// With probe it also reports whether another row exists after this page: the
// tree asks for one row more (the Recent slice looks one row further). For a
// view other than Recent, the OFFSET query's TotalSize counts the rows after
// its own LIMIT and OFFSET, which still holds when the engine returns a page of
// at most 2,000 rows. REST passes false, so its query and rows don't change.
//
// limit and offset must lie in 0..maxListViewPage; REST's listViewBounds keeps
// them there. Anything else fails closed before a query runs.
func listViewRows(ctx context.Context, s *Store, p Principal, v listviews.View, ast *soqleng.Query, limit, offset int, probe bool) ([]map[string]any, bool, error) {
	if limit < 0 || offset < 0 || limit > maxListViewPage || offset > maxListViewPage {
		return nil, false, invalid("NUMBER_OUTSIDE_VALID_RANGE", "List view page out of range")
	}
	want := limit
	if probe {
		want = limit + 1
	}
	if v.Builtin != "Recent" {
		ast.Limit = &want
		ast.Offset = &offset
	}
	result, e := runListViewQuery(ctx, s, p, ast)
	if e != nil {
		return nil, false, e
	}
	rows := result.Records
	more := false
	if v.Builtin == "Recent" {
		byID := map[string]map[string]any{}
		for _, row := range rows {
			id, _ := row["Id"].(string)
			byID[id] = row
		}
		rows = []map[string]any{}
		for _, id := range v.RecentIDs {
			if row := byID[id]; row != nil {
				rows = append(rows, row)
			}
		}
		start := min(offset, len(rows))
		rows = rows[start:min(start+want, len(rows))]
		more = probe && len(rows) > limit
	} else {
		more = probe && pageHasMore(len(rows), result.TotalSize, limit)
	}
	if more && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, more, nil
}

// maxListViewPage bounds a list view page's size and offset, as SOQL's OFFSET
// and the engine's batch do.
const maxListViewPage = 2000

// pageHasMore tells from one OFFSET query, asked for limit+1 rows, whether a
// row exists after the page: the engine returns at most one batch of rows, so
// with limit 2,000 only total, its count after LIMIT and OFFSET, shows the
// extra row.
func pageHasMore(rows, total, limit int) bool {
	return rows > limit || total > limit
}
