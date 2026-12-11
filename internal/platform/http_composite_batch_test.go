package platform

import (
	"errors"
	"strings"
	"testing"
)

func batchJSON(subs ...string) string { return `{"batchRequests":[` + strings.Join(subs, ",") + `]}` }

const batchGet = `{"method":"GET","url":"v65.0/sobjects/Account/001000000000000AAA"}`

func batchMany(sub string, n int) string {
	subs := make([]string, n)
	for i := range subs {
		subs[i] = sub
	}
	return batchJSON(subs...)
}

func TestDecodeCompositeBatch(t *testing.T) {
	decode := func(t *testing.T, input string) CompositeBatchRequest {
		t.Helper()
		req, err := decodeCompositeBatch(strings.NewReader(input))
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		return req
	}
	if req := decode(t, batchJSON(batchGet)); req.HaltOnError || len(req.BatchRequests) != 1 || req.BatchRequests[0].URL != apiBase+"sobjects/Account/001000000000000AAA" {
		t.Fatalf("plain GET: %+v", req)
	}
	if req := decode(t, `{"haltOnError":false,"batchRequests":[`+batchGet+`]}`); req.HaltOnError {
		t.Fatal("haltOnError false read as true")
	}
	if req := decode(t, `{"haltOnError":true,"batchRequests":[`+batchGet+`]}`); !req.HaltOnError {
		t.Fatal("haltOnError not read")
	}
	decode(t, batchJSON(`{"method":"POST","url":"/services/data/v65.0/sobjects/Account","richInput":{"Name":"x"}}`))
	if req := decode(t, batchJSON(`{"method":"POST","url":"v65.0/sobjects/Account","richInput":{"Name":"@{a.id}"}}`)); req.BatchRequests[0].Body["Name"] != "@{a.id}" {
		t.Fatalf("richInput not literal: %+v", req)
	}
	decode(t, batchMany(batchGet, 25))
	decode(t, batchMany(`{"method":"GET","url":"v65.0/query?q=SELECT+Id+FROM+Account"}`, 25))
	coll := decode(t, batchJSON(`{"method":"POST","url":"v65.0/composite/sobjects","richInput":{"records":[{"Name":"x"}]}}`))
	plans, err := planSubrequests(coll.BatchRequests, batchLimits)
	if err != nil || plans[0].itemErr == nil || !plans[0].literal {
		t.Fatalf("Collections request error must be an item error: %v %+v", err, plans)
	}

	post := `{"method":"POST","url":"v65.0/sobjects/Account","richInput":{"Name":"x"}}`
	compo, parser := "INVALID_COMPOSITE_REQUEST", "JSON_PARSER_ERROR"
	for name, c := range map[string]struct{ input, code string }{
		"empty-object":   {`{}`, compo},
		"no-subs":        {`{"batchRequests":[]}`, compo},
		"null-subs":      {`{"batchRequests":null}`, compo},
		"26-subs":        {batchMany(batchGet, 26), compo},
		"halt-null":      {`{"haltOnError":null,"batchRequests":[` + batchGet + `]}`, compo},
		"halt-string":    {`{"haltOnError":"true","batchRequests":[` + batchGet + `]}`, compo},
		"top-private":    {`{"private_marker":1,"batchRequests":[` + batchGet + `]}`, compo},
		"referenceId":    {batchJSON(strings.Replace(batchGet, `}`, `,"referenceId":"a"}`, 1)), compo},
		"body":           {batchJSON(strings.Replace(post, `"richInput"`, `"body"`, 1)), compo},
		"httpHeaders":    {batchJSON(strings.Replace(batchGet, `}`, `,"httpHeaders":{}}`, 1)), compo},
		"binaryPart":     {batchJSON(strings.Replace(batchGet, `}`, `,"binaryPartName":"f"}`, 1)), compo},
		"binaryAlias":    {batchJSON(strings.Replace(batchGet, `}`, `,"binaryPartNameAlias":"f"}`, 1)), compo},
		"post-no-input":  {batchJSON(`{"method":"POST","url":"v65.0/sobjects/Account"}`), compo},
		"get-input":      {batchJSON(strings.Replace(batchGet, `}`, `,"richInput":{}}`, 1)), compo},
		"input-null":     {batchJSON(strings.Replace(post, `{"Name":"x"}`, `null`, 1)), compo},
		"input-array":    {batchJSON(strings.Replace(post, `{"Name":"x"}`, `[]`, 1)), compo},
		"method-put":     {batchJSON(strings.Replace(post, `"POST"`, `"PUT"`, 1)), compo},
		"url-no-version": {batchJSON(strings.Replace(post, `v65.0/sobjects`, `sobjects`, 1)), compo},
		"url-slash":      {batchJSON(strings.Replace(post, `v65.0/`, `/v65.0/`, 1)), compo},
		"url-empty":      {batchJSON(strings.Replace(post, `v65.0/sobjects/Account`, ``, 1)), compo},
		"url-reference":  {batchJSON(strings.Replace(batchGet, `001000000000000AAA`, `@{a.id}`, 1)), compo},
		"null-sub":       {batchJSON(`null`), compo},
		"no-method":      {batchJSON(`{"url":"v65.0/sobjects/Account/001000000000000AAA"}`), compo},
		"no-url":         {batchJSON(`{"method":"GET"}`), compo},
		"url-null":       {batchJSON(`{"method":"GET","url":null}`), compo},
		"delete-input":   {batchJSON(`{"method":"DELETE","url":"v65.0/sobjects/Account/001000000000000AAA","richInput":{}}`), compo},
		"patch-no-input": {batchJSON(`{"method":"PATCH","url":"v65.0/sobjects/Account/001000000000000AAA"}`), compo},
		"url-dotdot":     {batchJSON(`{"method":"GET","url":"v65.0/../composite/batch"}`), compo},
		"url-dot":        {batchJSON(`{"method":"GET","url":"v65.0/sobjects/./Account"}`), compo},
		"bad-json":       {`{`, parser},
		"trailing":       {batchJSON(batchGet) + ` {}`, parser},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := decodeCompositeBatch(strings.NewReader(c.input))
			var api *APIError
			if !errors.As(err, &api) || api.Status != 400 || api.Code != c.code || strings.Contains(api.Message, "private_marker") {
				t.Fatalf("got %v, want 400 %s", err, c.code)
			}
		})
	}
}

func TestBatchURL(t *testing.T) {
	if u, ok := batchURL("v65.0/query?q=x"); !ok || u != "/services/data/v65.0/query?q=x" {
		t.Fatalf("relative: %q %v", u, ok)
	}
	if u, ok := batchURL("v64.0/sobjects/Account"); !ok || u != "/services/data/v64.0/sobjects/Account" {
		t.Fatalf("other version: %q %v", u, ok)
	}
	if u, ok := batchURL("/services/data/v65.0/sobjects/Account"); !ok || u != "/services/data/v65.0/sobjects/Account" {
		t.Fatalf("absolute: %q %v", u, ok)
	}
	for _, bad := range []string{"vX/sobjects", "services/data/v65.0", "", "/v65.0/sobjects/Account"} {
		if _, ok := batchURL(bad); ok {
			t.Fatalf("%q accepted", bad)
		}
	}
	// Another version plans as an unsupported route: an item 404 at run time.
	plans, err := planSubrequests([]CompositeSubrequest{{Method: "GET", URL: "/services/data/v64.0/sobjects/Account", ReferenceID: "b0"}}, batchLimits)
	if err != nil || plans[0].route.kind != routeUnsupported {
		t.Fatalf("v64.0: %v %+v", err, plans)
	}
}
