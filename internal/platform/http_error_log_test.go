package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// A failure without an API answer says "Request failed" to the client, so the
// log names its kind, but never its text, which could hold record data.
func TestUnexpectedErrorIsLoggedWithoutItsText(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string // empty: nothing is logged
	}{
		{"database", fmt.Errorf("save: %w", &pgconn.PgError{Code: "22P02", Message: "secret-row"}), "database error 22P02"},
		{"time limit", fmt.Errorf("secret-row: %w", context.DeadlineExceeded), "time limit reached"},
		{"other", fmt.Errorf("secret-row: %w", errors.New("secret-row")), "*errors.errorString"},
		{"client left", context.Canceled, ""},
		{"API answer", problem(404, "NOT_FOUND", "secret-row"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			before := log.Writer()
			log.SetOutput(&out)
			defer log.SetOutput(before)
			writeError(httptest.NewRecorder(), tc.err)
			if got := out.String(); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) || strings.Contains(got, "secret-row") {
				t.Fatalf("log %q, want %q", got, tc.want)
			}
		})
	}
}
