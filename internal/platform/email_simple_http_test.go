package platform

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"testing"
)

const emailSimplePath = "actions/standard/emailSimple"

func TestActionsList(t *testing.T) {
	f := newEmailFixture(t)
	code, body := f.do("GET", "actions/standard", "", false)
	want := map[string]any{"actions": []any{map[string]any{"label": "Send Email", "name": "emailSimple", "type": "EMAILSIMPLE",
		"url": "/services/data/v65.0/actions/standard/emailSimple"}}}
	if code != 200 || !reflect.DeepEqual(body, want) {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ = f.do("POST", "actions/standard", "{}", false); code != 405 {
		t.Fatalf("POST list: %d", code)
	}
	if code, _ = f.do("GET", "actions/standard/nope", "", false); code != 404 {
		t.Fatalf("unknown action: %d", code)
	}
}

func TestEmailSimpleDescribe(t *testing.T) {
	f := newEmailFixture(t)
	code, body := f.do("GET", emailSimplePath, "", false)
	d, _ := body.(map[string]any)
	if code != 200 || d["label"] != "Send Email" || d["name"] != "emailSimple" || d["type"] != "EMAILSIMPLE" || d["category"] != "Email" ||
		d["standard"] != true || !reflect.DeepEqual(d["outputs"], []any{}) {
		t.Fatalf("%d %v", code, body)
	}
	want := []struct {
		name, typ string
		max       float64
	}{{"emailAddresses", "STRING", 1}, {"emailAddressesArray", "STRING", 150}, {"ccRecipientAddressList", "STRING", 1},
		{"ccRecipientAddressCollection", "STRING", 150}, {"bccRecipientAddressList", "STRING", 1}, {"bccRecipientAddressCollection", "STRING", 150},
		{"senderType", "STRING", 1}, {"senderAddress", "STRING", 1}, {"emailSubject", "STRING", 1}, {"emailBody", "TEXTAREA", 1},
		{"sendRichBody", "BOOLEAN", 1}, {"useLineBreaks", "BOOLEAN", 1}, {"emailTemplateId", "STRING", 1}, {"attachmentId", "STRING", 1},
		{"attachmentIdCollection", "STRING", 150}, {"recipientId", "STRING", 1}, {"relatedRecordId", "ID", 1}, {"logEmailOnSend", "BOOLEAN", 1},
		{"addThreadingTokenToBody", "BOOLEAN", 1}, {"addThreadingTokenToSubject", "BOOLEAN", 1}}
	inputs, _ := d["inputs"].([]any)
	if len(inputs) != 20 {
		t.Fatalf("%d inputs", len(inputs))
	}
	for i, w := range want {
		in := inputs[i].(map[string]any)
		if in["name"] != w.name || in["type"] != w.typ || in["maxOccurs"] != w.max || in["required"] != false || in["description"] == "" {
			t.Errorf("input %d: %v, want %+v", i, in, w)
		}
	}
	if code, _ = f.do("DELETE", emailSimplePath, "", false); code != 405 {
		t.Fatalf("DELETE: %d", code)
	}
}

// postEmail posts inputs and returns the status and result entries.
func postEmail(t *testing.T, f emailFixture, payload string) (int, []map[string]any) {
	t.Helper()
	code, body := f.do("POST", emailSimplePath, payload, false)
	raw, _ := json.Marshal(body)
	var out []map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%d %v", code, body)
	}
	return code, out
}

func TestEmailSimpleMixedBatch(t *testing.T) {
	f := newEmailFixture(t)
	code, out := postEmail(t, f, `{"inputs":[{"emailAddresses":"to@example.com","emailSubject":"First","emailBody":"x"},
		{"emailAddresses":"to@example.com","emailBody":"x"}]}`)
	if code != 400 || len(out) != 2 || out[0]["isSuccess"] != true || out[0]["errors"] != nil || out[1]["isSuccess"] != false {
		t.Fatalf("%d %v", code, out)
	}
	errs, _ := out[1]["errors"].([]any)
	want := []any{map[string]any{"statusCode": "REQUIRED_FIELD_MISSING", "message": "Because you didn't specify an Email Template ID, the Subject parameter is required.", "fields": []any{}}}
	if !reflect.DeepEqual(errs, want) {
		t.Fatalf("errors %v", errs)
	}
	if n := len(f.sink.Messages()); n != 1 {
		t.Fatalf("sink got %d", n)
	}
}

func TestEmailSimpleEmptyInputs(t *testing.T) {
	f := newEmailFixture(t)
	if code, out := postEmail(t, f, `{"inputs":[]}`); code != 200 || len(out) != 0 || out == nil {
		t.Fatalf("%d %v", code, out)
	}
}

func TestEmailSimpleNoInputsKey(t *testing.T) {
	f := newEmailFixture(t)
	want := []any{map[string]any{"errorCode": "BAD_REQUEST", "message": "Invalid Request Body"}}
	for _, payload := range []string{`{}`, `{"inputs":null}`, `{"inputs":{}}`, `{"inputs":[1]}`, `not json`, ``} {
		if code, body := f.do("POST", emailSimplePath, payload, false); code != 400 || !reflect.DeepEqual(body, want) {
			t.Errorf("%q: %d %v", payload, code, body)
		}
	}
}

func TestEmailSimpleResultShape(t *testing.T) {
	f := newEmailFixture(t)
	_, out := postEmail(t, f, `{"inputs":[{"emailAddresses":"to@example.com","emailSubject":"Hi","emailBody":"x"},{"emailSubject":"Hi","emailBody":"x"}]}`)
	keys := []string{"actionName", "errors", "expectedError", "invocationId", "isSuccess", "outcome", "outputValues", "sortOrder", "version"}
	for i, r := range out {
		var got []string
		for k := range r {
			got = append(got, k)
		}
		sort.Strings(got)
		if !slices.Equal(got, keys) {
			t.Fatalf("result %d keys %v", i, got)
		}
		if r["actionName"] != "emailSimple" || r["expectedError"] != false || r["invocationId"] != nil || r["outcome"] != nil ||
			r["outputValues"] != nil || r["sortOrder"] != float64(-1) || r["version"] != float64(1) {
			t.Fatalf("result %d: %v", i, r)
		}
	}
	errs, _ := out[1]["errors"].([]any)
	if len(errs) != 1 || errs[0].(map[string]any)["statusCode"] != "EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR" {
		t.Fatalf("errors %v", out[1]["errors"])
	}
}
