package metadata

import (
	"strings"
	"testing"
)

func TestStoredNameTakenPinsCollation(t *testing.T) {
	if !strings.Contains(storedNameTakenSQL, "lower(api_name COLLATE pg_c_utf8)=lower($3 COLLATE pg_c_utf8)") {
		t.Fatal(storedNameTakenSQL)
	}
}
