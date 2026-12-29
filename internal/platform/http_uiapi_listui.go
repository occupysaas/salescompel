package platform

import (
	"context"
	"net/http"

	"salescompel/internal/listviews"
	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// serveUIListUI answers GET ui-api/list-ui/{listViewId} and
// ui-api/list-ui/{object}/{listViewApiName} (D100-22): the List Info and the
// List Record Collection that list-records builds, read as the caller in one
// transaction by uiListTx, which also records the view's use (D100-10). Its
// parameters are those of a list-records GET, checked before the store is
// asked; the answer carries an ETag and answers 304 to a matching
// If-None-Match (D100-45).
func serveUIListUI(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object, idOrName string, byName bool) {
	pg := uiapi.ListPaging
	if !byName {
		id, err := uiListViewID(idOrName)
		if err != nil {
			writeError(w, err)
			return
		}
		idOrName = id
	}
	// The raw query, as on list-records, so that a pair url.URL.Query would
	// drop is refused, never read as absent (D100-46).
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	lp, err := uiapi.ParseListParams(q, pg, uiapi.MaxListSort)
	if err != nil {
		writeError(w, err)
		return
	}
	var info, collection map[string]any
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		var e error
		info, collection, e = txStore.uiListTx(ctx, p, object, idOrName, byName, lp, pg)
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, uiapi.ListUI(info, collection), nil)
}

// serveUIListSummaries answers GET ui-api/list-ui/{object} (D100-23): the
// list views of object the caller may see, as REST's list view collection
// orders them, or with recentListsOnly the ones the caller used, newest
// first. Its parameters are checked before the store is asked. It records
// nothing (D100-10). A hidden object answers as an unknown one (D100-03).
func serveUIListSummaries(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string) {
	pg := uiapi.SummaryPaging
	q, err := uiapi.ListQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, err)
		return
	}
	sp, err := uiapi.ParseSummaryParams(q, pg)
	if err != nil {
		writeError(w, err)
		return
	}
	var out map[string]any
	err = s.within(ctx, p, func(txStore *Store, p Principal) error {
		if p.Catalog == nil {
			return uiapi.NotFound()
		}
		o, e := p.Catalog.Object(object)
		if e != nil || !o.Searchable || !records.Readable(p, o.Name) {
			return uiapi.NotFound()
		}
		var views []listviews.View
		if sp.RecentOnly {
			views, e = listviews.Recent(ctx, txStore.tx, p, o.Name)
		} else {
			views, e = listviews.List(ctx, txStore.tx, p, o.Name)
		}
		if e != nil {
			return uiListStoreError(e)
		}
		out = uiapi.ListSummaries(o.Name, views, sp.Page, pg, sp.Query, sp.RecentOnly)
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, out, nil)
}
