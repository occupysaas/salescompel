package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// batchItem is one Batch subrequest in wire form; path is relative to
// /services/data/ (v65.0/...).
func batchItem(method, path, body string) string {
	item := `{"method":"` + method + `","url":"` + path + `"`
	if body != "" {
		item += `,"richInput":` + body
	}
	return item + `}`
}

// decodeBatch builds a request through the real Batch decoder.
func decodeBatch(t *testing.T, halt bool, items ...string) CompositeBatchRequest {
	t.Helper()
	body := `{"haltOnError":` + strconv.FormatBool(halt) + `,"batchRequests":[` + strings.Join(items, ",") + `]}`
	req, err := decodeCompositeBatch(strings.NewReader(body))
	if err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return req
}

func runBatch(t *testing.T, s *Store, p Principal, req CompositeBatchRequest) CompositeBatchResponse {
	t.Helper()
	out, err := s.CompositeBatch(context.Background(), p, req)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	return out
}

func batchStatuses(out CompositeBatchResponse) []int {
	got := []int{}
	for _, r := range out.Results {
		got = append(got, r.StatusCode)
	}
	return got
}

func batchCode(t *testing.T, r CompositeBatchResult) string {
	t.Helper()
	list, ok := r.Result.([]*APIError)
	if !ok || len(list) != 1 {
		t.Fatalf("not an error result: %#v", r)
	}
	return list[0].Code
}

// jsonMap returns a result body as plain JSON values.
func jsonMap(t *testing.T, v any) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(stringJSON(v)), &m); err != nil {
		t.Fatalf("result %#v: %v", v, err)
	}
	return m
}

func accountItem(name string) string {
	return batchItem("POST", "v65.0/sobjects/Account", `{"Name":"`+name+`"}`)
}

func TestCompositeBatchIndependent(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	out := runBatch(t, s, a, decodeBatch(t, false,
		accountItem("P51 b1"),
		batchItem("POST", "v65.0/sobjects/Contact", `{"Bogus":true}`),
		accountItem("P51 b3")))
	if !out.HasErrors || !reflect.DeepEqual(batchStatuses(out), []int{201, 400, 201}) || batchCode(t, out.Results[1]) != "INVALID_FIELD" {
		t.Fatalf("independent: %+v", out)
	}
	if countNamed(t, s, a, "P51 b1") != 1 || countNamed(t, s, a, "P51 b3") != 1 {
		t.Fatal("independent subrequests not committed")
	}
}

func TestCompositeBatchHaltOnError(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	out := runBatch(t, s, a, decodeBatch(t, true,
		accountItem("P51 b1"),
		batchItem("POST", "v65.0/sobjects/Contact", `{"Bogus":true}`),
		accountItem("P51 b3")))
	if !out.HasErrors || !reflect.DeepEqual(batchStatuses(out), []int{201, 400, 412}) {
		t.Fatalf("halt: %+v", out)
	}
	if got := stringJSON(out.Results[2].Result); got != `[{"errorCode":"BATCH_PROCESSING_HALTED","message":"Batch processing halted"}]` {
		t.Fatalf("halted result: %s", got)
	}
	if countNamed(t, s, a, "P51 b1") != 1 || countNamed(t, s, a, "P51 b3") != 0 {
		t.Fatal("halted subrequest ran or earlier one lost")
	}
}

func TestCompositeBatchSerialOrder(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	q := url.QueryEscape("SELECT Name FROM Account WHERE Name='P51 seen'")
	out := runBatch(t, s, a, decodeBatch(t, false, accountItem("P51 seen"), batchItem("GET", "v65.0/query?q="+q, "")))
	if out.HasErrors || !reflect.DeepEqual(batchStatuses(out), []int{201, 200}) {
		t.Fatalf("serial order: %+v", out)
	}
	if got := jsonMap(t, out.Results[1].Result)["totalSize"]; got != float64(1) {
		t.Fatalf("query did not see the earlier create: %v", got)
	}
}

func TestCompositeBatchResults(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	id, err := s.Create(context.Background(), a, "Account", map[string]any{"Name": "P51 original"})
	if err != nil {
		t.Fatal(err)
	}
	out := runBatch(t, s, a, decodeBatch(t, false,
		batchItem("PATCH", "v65.0/sobjects/Account/"+id, `{"Name":"P51 renamed"}`),
		batchItem("GET", "v65.0/sobjects/Account/"+id+"?fields=Name", ""),
		batchItem("DELETE", "v65.0/sobjects/Account/"+id, ""),
		batchItem("GET", "v65.0/limits", ""),
		batchItem("GET", "v64.0/sobjects/Account/"+id, "")))
	if !reflect.DeepEqual(batchStatuses(out), []int{204, 200, 204, 404, 404}) || !out.HasErrors {
		t.Fatalf("results: %+v", out)
	}
	if out.Results[0].Result != nil || stringJSON(out.Results[0].Result) != "null" || out.Results[2].Result != nil {
		t.Fatalf("204 results: %+v", out.Results)
	}
	if got := jsonMap(t, out.Results[1].Result)["Name"]; got != "P51 renamed" {
		t.Fatalf("read after update: %v", got)
	}
	if batchCode(t, out.Results[3]) != "NOT_FOUND" || batchCode(t, out.Results[4]) != "NOT_FOUND" {
		t.Fatalf("unsupported routes: %+v", out.Results)
	}
}

func TestCompositeBatchLiteralText(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	out := runBatch(t, s, a, decodeBatch(t, false, accountItem("@{a.id}")))
	if out.HasErrors || !reflect.DeepEqual(batchStatuses(out), []int{201}) {
		t.Fatalf("literal: %+v", out)
	}
	id, _ := jsonMap(t, out.Results[0].Result)["id"].(string)
	row, err := s.Read(context.Background(), a, "Account", id, "Name")
	if err != nil || row["Name"] != "@{a.id}" {
		t.Fatalf("name not literal: %v %v", err, row)
	}
}

// Batch has no references: a Collections body that looks like one is used as is.
func TestCompositeBatchLiteralCollections(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	out := runBatch(t, s, a, decodeBatch(t, false,
		batchItem("POST", "v65.0/composite/sobjects", `{"records":[{"attributes":{"type":"Account"},"Name":"@{a.id}"}]}`)))
	if out.HasErrors || !reflect.DeepEqual(batchStatuses(out), []int{200}) {
		t.Fatalf("literal collections: %+v", out)
	}
	if countNamed(t, s, a, "@{a.id}") != 1 {
		t.Fatal("collections name not stored literally")
	}
}

func TestCompositeBatchStorageFailure(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	// run calls executeBatch in the tenant scope, with a request transaction
	// whose savepoints fail after the first `after`.
	run := func(name string, after int) (res CompositeBatchResponse, err error) {
		req := decodeBatch(t, false, accountItem(name), accountItem(name))
		err = s.within(ctx, a, func(st *Store, p Principal) error {
			var e error
			res, e = executeBatch(ctx, st, p, req, func(ctx context.Context) (pgx.Tx, error) {
				tx, e := st.begin(ctx)
				return &failingSavepointTx{Tx: tx, after: after}, e
			})
			return e
		})
		return res, err
	}
	// Control: the same setup writes both records when no savepoint fails.
	ok, err := run("P51 bstorage control", 10)
	if err != nil || !reflect.DeepEqual(batchStatuses(ok), []int{201, 201}) || countNamed(t, s, a, "P51 bstorage control") != 2 {
		t.Fatalf("control run: %v %+v", err, ok)
	}
	res, err := run("P51 bstorage", 1)
	var api *APIError
	if !errors.As(err, &api) || api.Status != 500 || api.Code != "SERVER_UNAVAILABLE" || len(res.Results) != 0 || countNamed(t, s, a, "P51 bstorage") != 0 {
		t.Fatalf("storage failure: %v %+v", err, res)
	}
}

// A Collections subrequest with allOrNone that fails keeps its item array as
// the Batch result, as the standalone route answers it (b1r: result is the
// subrequest's body); the outer Batch is never all-or-none.
func TestCompositeBatchCollectionsAllOrNone(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	body := `{"allOrNone":true,"records":[{"attributes":{"type":"Account"},"Name":"P51 baon"},{"attributes":{"type":"Account"},"Bogus__c":1}]}`
	out := runBatch(t, s, a, decodeBatch(t, false, batchItem("POST", "v65.0/composite/sobjects", body), accountItem("P51 baon after")))
	if out.HasErrors || !reflect.DeepEqual(batchStatuses(out), []int{200, 201}) {
		t.Fatalf("all-or-none collections: %+v", out)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(stringJSON(out.Results[0].Result)), &items); err != nil || len(items) != 2 {
		t.Fatalf("item array: %v %s", err, stringJSON(out.Results[0].Result))
	}
	for i, it := range items {
		if it["success"] != false {
			t.Fatalf("item %d: %v", i, it)
		}
	}
	if countNamed(t, s, a, "P51 baon") != 0 || countNamed(t, s, a, "P51 baon after") != 1 {
		t.Fatal("rows after all-or-none collections failure")
	}
}

// A planning error passed straight to executeBatch, past the decoder, is the
// request error itself: 400 INVALID_COMPOSITE_REQUEST, no request transaction
// is begun and nothing is written. spec: Plan 51, Decision 4
func TestCompositeBatchPlanningError(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	one := decodeBatch(t, false, accountItem("P51 bplan")).BatchRequests[0]
	over := make([]CompositeSubrequest, maxBatchSubrequests+1)
	for i := range over {
		over[i] = one
		over[i].ReferenceID = "b" + strconv.Itoa(i)
	}
	dup := []CompositeSubrequest{one, one}
	for name, subs := range map[string][]CompositeSubrequest{"empty": {}, "over limit": over, "duplicate id": dup} {
		begun := false
		var res CompositeBatchResponse
		err := s.within(ctx, a, func(st *Store, p Principal) error {
			var e error
			res, e = executeBatch(ctx, st, p, CompositeBatchRequest{BatchRequests: subs}, func(ctx context.Context) (pgx.Tx, error) {
				begun = true
				return st.begin(ctx)
			})
			return e
		})
		var api *APIError
		if !errors.As(err, &api) || api.Status != 400 || api.Code != "INVALID_COMPOSITE_REQUEST" || begun || len(res.Results) != 0 {
			t.Fatalf("%s: %v begun=%v %+v", name, err, begun, res)
		}
	}
	if countNamed(t, s, a, "P51 bplan") != 0 {
		t.Fatal("planning error wrote a row")
	}
}
