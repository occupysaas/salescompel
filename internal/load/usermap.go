package load

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

// UserMapping is the --users file: source user ID (18 characters) to a
// SalesCompel username, "create" or "skip".
type UserMapping map[string]string

// ReadUserMapping reads a CSV with the header SourceUserId,Target. Errors
// name row numbers and source IDs, never targets.
func ReadUserMapping(r io.Reader) (UserMapping, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = 2
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return nil, errors.New("users file: empty, want header SourceUserId,Target")
	}
	if err != nil {
		return nil, fmt.Errorf("users file: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(header[0], "\ufeff")), "SourceUserId") || !strings.EqualFold(strings.TrimSpace(header[1]), "Target") {
		return nil, errors.New("users file: header must be SourceUserId,Target")
	}
	out := UserMapping{}
	for row := 2; ; row++ {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("users file row %d: %w", row, err)
		}
		id, ok := normalizeID(strings.TrimSpace(rec[0]))
		if !ok || !strings.HasPrefix(id, "005") {
			return nil, fmt.Errorf("users file row %d: SourceUserId is not a user ID", row)
		}
		target := strings.TrimSpace(rec[1])
		switch lower := strings.ToLower(target); {
		case target == "":
			return nil, fmt.Errorf("users file row %d: Target is empty", row)
		case lower == "create" || lower == "skip":
			target = lower
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("users file row %d: source user %s appears twice", row, id)
		}
		out[id] = target
	}
}
