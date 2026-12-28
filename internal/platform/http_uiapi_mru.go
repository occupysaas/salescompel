package platform

import (
	"context"
	"net/http"

	"salescompel/internal/listviews"
	"salescompel/internal/uiapi"
)

// serveUIMRURecords answers GET ui-api/mru-list-records/{object} as GET
// list-records/{object}/__Recent answers (D100-24): the caller's own recent
// records of the object that the caller may still read, newest first, with
// the use of the Recent list recorded (D100-10). sortBy is refused there,
// since the list is always in recency order (D100-19).
func serveUIMRURecords(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string) {
	serveUIListRecords(s, ctx, p, w, r, object, listviews.RecentName, true)
}

// serveUIMRUUI answers GET ui-api/mru-list-ui/{object} as GET
// list-ui/{object}/__Recent answers (D100-22, D100-24).
func serveUIMRUUI(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string) {
	serveUIListUI(s, ctx, p, w, r, object, listviews.RecentName, true)
}

// serveUIMRUInfo answers GET ui-api/mru-list-info/{object} (D100-24): the
// List Info of the object's Recent list, the info list-ui gives for
// __Recent, read as the caller. It takes no parameter, so every name is
// ignored (D100-48); a query that does not parse is refused before anything
// is read, as on the other list resources (D100-46). It records nothing
// (D100-10). A hidden object answers as an unknown one (D100-03). The answer
// carries an ETag and answers 304 to a matching If-None-Match (D100-45).
func serveUIMRUInfo(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string) {
	if _, err := uiapi.ListQuery(r.URL.RawQuery); err != nil {
		writeError(w, err)
		return
	}
	var info map[string]any
	err := s.within(ctx, p, func(txStore *Store, p Principal) error {
		o, v, e := txStore.uiListView(ctx, p, object, listviews.RecentName, true)
		if e != nil {
			return e
		}
		_, _, info, e = uiPrepareList(p, o, v, nil, uiDescriber(p))
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeUITagged(w, r, info, nil)
}
