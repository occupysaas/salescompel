package platform

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
)

// serveTerritories is candidate/territories/runRules: it runs the active
// territory model's active assignment rules over every account in separate
// transactions and answers how many accounts it read (Plan 82, D82-10). The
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
	var run records.TerritoryRun
	var err error
	for !run.Done && err == nil {
		err = s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
			return sc.recordTx(p).RunTerritoryBatch(ctx, &run)
		})
	}
	if errors.Is(err, records.ErrNoActiveTerritoryModel) {
		err = invalid("INVALID_OPERATION", "No territory model is active.")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"accounts": run.Accounts})
}
