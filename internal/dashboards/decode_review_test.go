package dashboards

import (
	"encoding/json"
	"testing"
)

func TestComponentRejectsUnknownAndWrongCaseKeys(t *testing.T) {
	for _, raw := range []string{`{"mesure":0}`, `{"Measure":0}`, `{"reportID":"source"}`} {
		var c Component
		if e := json.Unmarshal([]byte(raw), &c); e == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
