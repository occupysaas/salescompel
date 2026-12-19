package platform

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// serveDefaultValues answers GET candidate/sobjects/{object}/defaultValues:
// the default-value formulas of the object's fields that the caller can
// read, evaluated for the caller now, as a create that names none of them
// would store them (Plan 64). The app pre-fills its new-record form from
// it. A field whose formula gives blank or an error is left out. An object
// the caller can't read answers 404 (D33-02), one it can't create 403.
func serveDefaultValues(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string) {
	if !method(w, r, "GET") {
		return
	}
	var values map[string]any
	err := s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(sc *Store, p Principal) error {
		var e error
		values, e = sc.recordTx(p).DefaultValues(ctx, object)
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"defaultValues": values})
}
