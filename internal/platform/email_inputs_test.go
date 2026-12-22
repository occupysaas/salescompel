package platform

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func rawInput(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestParseEmailInputRules(t *testing.T) {
	const ok = `"emailAddresses":"a@example.com","emailSubject":"Hi","emailBody":"Body"`
	many := make([]string, 151)
	for i := range many {
		many[i] = `"x@example.com"`
	}
	for _, tc := range []struct{ name, input, code, message string }{
		{"boolean as string", `{` + ok + `,"logEmailOnSend":"true"}`, "INVALID_ARGUMENT_TYPE", "Unexpected data type for logEmailOnSend: expected boolean"},
		{"string as number", `{"emailAddresses":"a@example.com","emailSubject":7,"emailBody":"Body"}`, "INVALID_ARGUMENT_TYPE", "Unexpected data type for emailSubject: expected string"},
		{"type before subject", `{"sendRichBody":1}`, "INVALID_ARGUMENT_TYPE", "Unexpected data type for sendRichBody: expected boolean"},
		{"unknown sender type", `{` + ok + `,"senderType":"Nobody"}`, "INVALID_ARGUMENT_TYPE", "Invalid sender type: Nobody"},
		{"workflow sender", `{` + ok + `,"senderType":"DefaultWorkflowUser"}`, "INVALID_ARGUMENT_TYPE", "Only the CurrentUser sender type is supported."},
		{"org-wide sender", `{"senderType":"OrgWideEmailAddress"}`, "INVALID_ARGUMENT_TYPE", "Only the CurrentUser sender type is supported."},
		{"template", `{` + ok + `,"emailTemplateId":"00X000000000001"}`, "REQUIRED_FIELD_MISSING", "Because you specified an Email Template ID, the Recipient ID parameter is required."},
		{"attachment", `{` + ok + `,"attachmentId":"069000000000001"}`, "INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"},
		{"attachment collection", `{` + ok + `,"attachmentIdCollection":["069000000000001"]}`, "INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"},
		{"threading body", `{` + ok + `,"addThreadingTokenToBody":true}`, "INVALID_INPUT", "Email threading tokens aren't supported yet."},
		{"threading subject", `{` + ok + `,"addThreadingTokenToSubject":true}`, "INVALID_INPUT", "Email threading tokens aren't supported yet."},
		{"no subject", `{"emailAddresses":"a@example.com","emailBody":"Body"}`, "REQUIRED_FIELD_MISSING", "Because you didn't specify an Email Template ID, the Subject parameter is required."},
		{"no body", `{"emailAddresses":"a@example.com","emailSubject":"Hi"}`, "REQUIRED_FIELD_MISSING", "Because you didn't specify an Email Template ID, the Body parameter is required."},
		{"too many", `{"emailSubject":"Hi","emailBody":"Body","ccRecipientAddressCollection":[` + strings.Join(many, ",") + `]}`, "INVALID_INPUT", "You can send an email to at most 150 addresses in each of To, Cc and Bcc."},
		{"no recipients", `{"emailSubject":"Hi","emailBody":"Body","recipientId":"003000000000001"}`, "EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "0 recipients"},
		{"invalid address", `{"emailAddresses":"a@example.com, not-an-address","bccRecipientAddressList":"Bob <b@example.com>","emailSubject":"Hi","emailBody":"Body"}`, "EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: not-an-address,Bob <b@example.com>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseEmailInput(rawInput(t, tc.input))
			if err == nil || err.StatusCode != tc.code || err.Message != tc.message {
				t.Fatalf("got %+v, want %s %q", err, tc.code, tc.message)
			}
		})
	}
}

func TestParseEmailInputIgnoresUnknownAndReadsAll(t *testing.T) {
	in, err := parseEmailInput(rawInput(t, `{"nonsense":5,"emailAddresses":"a@example.com","emailSubject":"Hi","emailBody":"<b>x</b>",
		"sendRichBody":true,"logEmailOnSend":true,"senderType":"CurrentUser","recipientId":"003000000000001","relatedRecordId":"001000000000001","emailTemplateId":null}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.Subject != "Hi" || in.Body != "<b>x</b>" || !in.Rich || !in.Log || in.RecipientID != "003000000000001" || in.RelatedID != "001000000000001" {
		t.Fatalf("%+v", in)
	}
}

func TestParseCommaListWithSpaces(t *testing.T) {
	in, err := parseEmailInput(rawInput(t, `{"emailAddresses":"a@example.com, b@example.com ,c@example.com","emailAddressesArray":[" d@example.com"],
		"ccRecipientAddressList":"e@example.com","bccRecipientAddressCollection":["f@example.com"],"emailSubject":"Hi","emailBody":"Body"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(in.To, []string{"a@example.com", "b@example.com", "c@example.com", "d@example.com"}) ||
		!slices.Equal(in.Cc, []string{"e@example.com"}) || !slices.Equal(in.Bcc, []string{"f@example.com"}) {
		t.Fatalf("%+v", in)
	}
}

func TestParseEmailInputRefusesLineBreaks(t *testing.T) {
	for _, s := range []string{
		`{"emailAddresses":"a@example.com","emailSubject":"Hi\r\nBcc: evil@example.com","emailBody":"Body"}`,
		`{"emailAddresses":"a@example.com\r\nBcc: evil@example.com","emailSubject":"Hi","emailBody":"Body"}`,
	} {
		if _, err := parseEmailInput(rawInput(t, s)); err == nil {
			t.Fatalf("%s: accepted", s)
		}
	}
}
