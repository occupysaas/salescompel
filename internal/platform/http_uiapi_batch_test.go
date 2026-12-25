package platform

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// uiBatch reads ui-api/records/batch/<ids>?<query> as f.
func uiBatch(f readFixture, ids []string, query string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/records/batch/"+strings.Join(ids, ",")+"?"+query, "", false)
}

// uiBatchResults reads a batch as f and returns its results list and its
// hasErrors; anything but such a 200 answer fails the test.
func uiBatchResults(t *testing.T, f readFixture, ids []string, query string) ([]any, bool) {
	t.Helper()
	code, body := uiBatch(f, ids, query)
	m, _ := body.(map[string]any)
	results, ok := m["results"].([]any)
	hasErrors, isBool := m["hasErrors"].(bool)
	if code != 200 || !ok || !isBool || len(m) != 2 {
		t.Fatal(code, body)
	}
	return results, hasErrors
}

// uiEntry is entry i of results as its status and result.
func uiEntry(t *testing.T, results []any, i int) (float64, any) {
	t.Helper()
	e, _ := results[i].(map[string]any)
	status, _ := e["statusCode"].(float64)
	if len(e) != 2 {
		t.Fatal(results[i])
	}
	return status, e["result"]
}

// storedViews is the record ids of f's user's stored recent views.
func storedViews(t *testing.T, f readFixture) []string {
	t.Helper()
	rows, e := f.s.pool.Query(t.Context(), "SELECT record_id FROM sc_ui.recent_views WHERE tenant_id=$1 AND user_id=$2 ORDER BY record_id", f.tenant, f.user)
	if e != nil {
		t.Fatal(e)
	}
	ids, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		t.Fatal(e)
	}
	return ids
}

func TestUIRecordBatch(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	other := f.newUser("ui-batch", "Standard User")
	account := other.created("Account", `{"Name":"Batch account"}`)
	contact := other.created("Contact", `{"LastName":"Batch","AccountId":"`+account+`"}`)
	unknown := "001000000000001" + idChecksum("001000000000001")
	t.Run("two objects", func(t *testing.T) {
		results, hasErrors := uiBatchResults(t, other, []string{contact, account, contact}, "fields=Account.Name,Contact.LastName")
		if hasErrors || len(results) != 3 {
			t.Fatal(results)
		}
		for i, want := range []struct{ object, id, field string }{{"Contact", contact, "LastName"}, {"Account", account, "Name"}, {"Contact", contact, "LastName"}} {
			status, result := uiEntry(t, results, i)
			rec, _ := result.(map[string]any)
			if fields := uiFields(t, rec); status != 200 || rec["apiName"] != want.object || rec["id"] != want.id || len(fields) != 1 || fields[want.field] == nil {
				t.Fatal(i, results[i])
			}
		}
	})
	t.Run("updateMru", func(t *testing.T) {
		// A view for each record returned, none for a record hidden by
		// sharing, none without updateMru. The stored rows are read, since
		// GET recent would leave out a hidden record's view.
		forgetViews(t, other)
		uiBatchResults(t, other, []string{contact, account, f.account}, "fields=Account.Name,Contact.LastName")
		if ids := storedViews(t, other); len(ids) != 0 {
			t.Fatal("viewed without updateMru", ids)
		}
		uiBatchResults(t, other, []string{contact, account, f.account}, "fields=Account.Name,Contact.LastName&updateMru=true")
		if ids := storedViews(t, other); len(ids) != 2 || !slices.Contains(ids, contact) || !slices.Contains(ids, account) {
			t.Fatal(ids)
		}
	})
	t.Run("etag", func(t *testing.T) {
		w := uiGet(other, "records/batch/"+account+"?fields=Account.Name")
		etag := w.Header().Get("ETag")
		if w.Code != 200 || !regexp.MustCompile(`^"[0-9a-f]{16}"$`).MatchString(etag) || w.Header().Get("Last-Modified") != "" {
			t.Fatal(w.Code, w.Header(), w.Body.String())
		}
		if w := uiGet(other, "records/batch/"+account+"?fields=Account.Name", "If-None-Match", etag); w.Code != 304 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body.String())
		}
	})
	t.Run("hidden and unknown record", func(t *testing.T) {
		results, hasErrors := uiBatchResults(t, other, []string{account, f.account, unknown}, "fields=Account.Name")
		if status, _ := uiEntry(t, results, 0); !hasErrors || status != 200 {
			t.Fatal(results)
		}
		want := map[string]any{"statusCode": float64(404), "result": uiNotFound}
		if !reflect.DeepEqual(results[1], want) || !reflect.DeepEqual(results[2], want) {
			t.Fatal(results)
		}
	})
	t.Run("name of an object not in the batch", func(t *testing.T) {
		code, body := uiBatch(other, []string{account}, "fields=Account.Name,Contact.LastName")
		wantUIBody(t, "fields", code, body, 400, uiFieldRefused)
		results, hasErrors := uiBatchResults(t, other, []string{account}, "fields=Account.Name&optionalFields=Contact.LastName")
		if status, _ := uiEntry(t, results, 0); hasErrors || len(results) != 1 || status != 200 {
			t.Fatal(results)
		}
		// No visible object in the batch: every entry is the not-found one,
		// whatever the names (D99-13), as for a hidden object's id.
		unknownPrefix := "zZz000000000001" + idChecksum("zZz000000000001")
		results, hasErrors = uiBatchResults(t, other, []string{unknownPrefix}, "fields=Contact.LastName")
		if !hasErrors || !reflect.DeepEqual(results, []any{map[string]any{"statusCode": float64(404), "result": uiNotFound}}) {
			t.Fatal(results)
		}
	})
	t.Run("limits", func(t *testing.T) {
		ids := make([]string, 200)
		for i := range ids {
			ids[i] = account
		}
		results, hasErrors := uiBatchResults(t, other, ids, "fields=Account.Name")
		if hasErrors || len(results) != 200 {
			t.Fatal(len(results), hasErrors)
		}
		code, body := uiBatch(other, append(ids, account), "fields=Account.Name")
		wantFailure(t, "201 ids", code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		code, body = uiBatch(other, []string{account, "001xyz"}, "fields=Account.Name")
		wantFailure(t, "malformed id", code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		code, body = other.do("GET", "ui-api/records/batch/"+account+",?fields=Account.Name", "", false)
		wantFailure(t, "empty id", code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
	})
	// Last: hides Contact.AccountId from the Standard User for good.
	t.Run("a fields name fails its object alone", func(t *testing.T) {
		hideStandardField(t, f, "Contact.AccountId")
		var bodies []any
		for _, name := range []string{"Contact.AccountId", "Contact.NoSuch__c"} {
			results, hasErrors := uiBatchResults(t, other, []string{contact, account}, "fields=Account.Name,"+name)
			if status, _ := uiEntry(t, results, 1); !hasErrors || status != 200 {
				t.Fatal(name, results)
			}
			if !reflect.DeepEqual(results[0], map[string]any{"statusCode": float64(400), "result": uiFieldRefused}) {
				t.Fatal(name, results)
			}
			bodies = append(bodies, results)
		}
		if stringJSON(bodies[0]) != stringJSON(bodies[1]) {
			t.Fatal("hidden and unknown differ", bodies)
		}
		// The refused object is never read, so it gets no view.
		forgetViews(t, other)
		uiBatchResults(t, other, []string{contact, account}, "fields=Account.Name,Contact.AccountId&updateMru=true")
		if ids := storedViews(t, other); len(ids) != 1 || ids[0] != account {
			t.Fatal(ids)
		}
	})
}

func TestUIHiddenLooksMissingBatch(t *testing.T) {
	f := newWriteFixture(t)
	contact := f.created("Contact", `{"LastName":"Hidden object"}`)
	other := f.newUser("ui-batch-hidden", "Standard User")
	account := other.created("Account", `{"Name":"Visible"}`)
	f.revoke("Standard User", "Contact")
	unknownPrefix := "zZz000000000001" + idChecksum("zZz000000000001")
	results, hasErrors := uiBatchResults(t, other, []string{account, contact, unknownPrefix}, "fields=Account.Name")
	want := map[string]any{"statusCode": float64(404), "result": uiNotFound}
	if status, _ := uiEntry(t, results, 0); !hasErrors || status != 200 || !reflect.DeepEqual(results[1], want) || !reflect.DeepEqual(results[2], want) {
		t.Fatal(results)
	}
}
