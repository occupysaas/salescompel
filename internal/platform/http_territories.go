package platform

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
)

// serveTerritories is candidate/territories/runRules: it runs the active
// territory model's active assignment rules over every account in one
// transaction and answers how many accounts it read (Plan 82, D82-10). The
// territory objects themselves are read and written through the record APIs.
func serveTerritories(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) != 1 || rest[0] != "runRules" {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return
	}
	if !method(w, r, "POST") {
		return
	}
	ctx := r.Context()
	var accounts int
	err := s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
		var e error
		accounts, e = sc.recordTx(p).RunTerritoryRules(ctx)
		return e
	})
	if errors.Is(err, records.ErrNoActiveTerritoryModel) {
		err = invalid("INVALID_OPERATION", "No territory model is active.")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"accounts": accounts})
}
