package platform

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
)

func writeError(w http.ResponseWriter, err error) {
	var api *APIError
	if !errors.As(err, &api) {
		logUnexpected(err)
		api = &APIError{Status: 500, Code: "SERVER_UNAVAILABLE", Message: "Request failed"}
	}
	writeJSON(w, api.Status, api.List())
}

// logUnexpected names a failure the client only sees as "Request failed". It
// leaves out the error's text, which could hold record data.
func logUnexpected(err error) {
	var pg *pgconn.PgError
	var connect *pgconn.ConnectError
	kind := ""
	switch {
	case errors.Is(err, context.Canceled): // the client went away
		return
	case errors.As(err, &pg):
		kind = "database error " + pg.Code
	case errors.As(err, &connect):
		kind = "no database connection"
	case errors.Is(err, context.DeadlineExceeded):
		kind = "time limit reached"
	default:
		for next := err; next != nil; next = errors.Unwrap(next) {
			err = next
		}
		kind = fmt.Sprintf("%T", err)
	}
	log.Printf("request failed: %s", kind)
}
