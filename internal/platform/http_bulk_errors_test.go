package platform

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

var jobIDInMessage = regexp.MustCompile(`<7505[0-9A-Za-z]{11}>`)

// Every error in errors.json that a plain HTTP request can reach returns the
// observed status and body.
func TestBulkHTTPObservedErrors(t *testing.T) {
	var cases []struct {
		Case, ErrorCode, Message string
		Status                   int
		Request                  struct {
			Method, Path string
			Body         json.RawMessage
		}
	}
	if e := json.Unmarshal(bulkTestdata(t, "errors.json"), &cases); e != nil {
		t.Fatal(e)
	}
	skip := map[string]string{ // need an org or a worker this fixture does not have
		"bad-external-id-field": "Contact external IDs of the reference org", "external-id-not-indexed": "indexed fields of the reference org",
		"upsert-without-external-id": "Contact upsert in the reference org", "non-writable-object": "AccountHistory", "bad-assignment-rule": "G32-03: accepted and ignored",
		"hard-delete-not-permitted": "the fixture user has Modify All Data", "bad-soql": "Task 6 query validation messages",
		"bad-soql-field": "Task 6", "bad-soql-object": "Task 6", "child-subquery": "Task 6", "aggregate-count": "Task 6", "aggregate-group-by": "Task 6",
		"soql-offset": "Task 6", "query-bad-locator": "Task 6 results route", "query-max-records-zero": "Task 6 results route", "deleted-job-get": "covered below",
	}
	f := newReadFixture(t)
	for _, c := range cases {
		if c.Request.Path == "" {
			continue
		}
		if c.Status >= 500 {
			t.Logf("skipped %s: D32-17, SalesCompel answers 200 with the upload (TestBulkIngestHTTPResults)", c.Case)
			continue
		}
		if strings.Contains(c.Request.Path, "/jobs/query/") && strings.Contains(c.Request.Path, "/results") {
			t.Logf("skipped %s: query results belong to Task 7", c.Case)
			continue
		}
		if why, ok := skip[c.Case]; ok {
			t.Logf("skipped %s: %s", c.Case, why)
			continue
		}
		t.Run(c.Case, func(t *testing.T) {
			f.t = t
			path := strings.SplitN(c.Request.Path, "/v65.0/", 2)[1]
			id := ""
			if m := regexp.MustCompile(`7505g00000Ab00[2-9]EAA`).FindString(path); m != "" {
				id = f.prepareJob(c.Case, strings.Contains(path, "/query/"))
				path = strings.Replace(path, m, id, 1)
			}
			var body string
			if raw := string(c.Request.Body); c.Request.Method == "POST" || c.Request.Method == "PATCH" {
				body = pyJSON(c.Request.Body)
				var s string
				if json.Unmarshal(c.Request.Body, &s) == nil {
					body = s
				}
			} else if raw != "" && raw != "null" && raw != "{}" {
				body = pyJSON(c.Request.Body)
				var s string
				if json.Unmarshal(c.Request.Body, &s) == nil {
					body = s
				}
			}
			ct := "application/json"
			switch {
			case c.Request.Method == "PUT":
				ct = "text/csv"
				if c.Case == "upload-wrong-content-type" {
					ct = "application/json"
				}
			case c.Case == "wrong-request-content-type":
				ct = "text/plain"
			}
			w := f.bulkReq(c.Request.Method, path, ct, strings.NewReader(body))
			want := jobIDInMessage.ReplaceAllString(c.Message, "<"+idPrefix(id)+">")
			var got []map[string]any
			if e := json.Unmarshal(w.Body.Bytes(), &got); e != nil || w.Code != c.Status || len(got) != 1 || got[0]["errorCode"] != c.ErrorCode || got[0]["message"] != want {
				t.Fatalf("got %d %s\nwant %d %s: %s", w.Code, w.Body.String(), c.Status, c.ErrorCode, want)
			}
		})
	}
}

func idPrefix(id string) string {
	if len(id) >= 15 {
		return id[:15]
	}
	return id
}

// prepareJob creates a job in the state the observed case ran against.
func (f readFixture) prepareJob(name string, query bool) string {
	if query {
		id := f.bulkMap(f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Id FROM Account"}`), 200)["id"].(string)
		if name == "abort-completed-query" {
			f.setBulkState(id, "JobComplete")
		}
		return id
	}
	id := f.newIngest("")
	upload := func() {
		if w := f.bulkReq("PUT", "jobs/ingest/"+id+"/batches", "text/csv", strings.NewReader("Name\nx\n")); w.Code != 201 {
			f.t.Fatal(w.Code, w.Body.String())
		}
	}
	switch name {
	case "close-twice", "second-upload", "abort-completed-ingest", "upload-when-closed", "upload-when-complete":
		upload()
		if name != "second-upload" {
			f.bulkJSON("PATCH", "jobs/ingest/"+id, `{"state":"UploadComplete"}`)
		}
		switch name {
		case "abort-completed-ingest", "upload-when-complete":
			f.setBulkState(id, "JobComplete")
		case "upload-when-closed":
			f.setBulkState(id, "InProgress")
		}
	}
	return id
}

// pyJSON writes compact JSON with ", " and ": " separators, the way the
// observation client wrote its bodies, so error positions line up.
func pyJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if e := json.Compact(&b, raw); e != nil {
		return string(raw)
	}
	var out strings.Builder
	in := false
	for i, c := range b.String() {
		out.WriteRune(c)
		switch {
		case c == '"' && (i == 0 || b.String()[i-1] != '\\'):
			in = !in
		case !in && (c == ',' || c == ':'):
			out.WriteByte(' ')
		}
	}
	return out.String()
}
