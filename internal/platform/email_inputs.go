package platform

import (
	"bytes"
	"encoding/json"
	"net/mail"
	"strings"

	"salescompel/internal/recordid"
)

// emailInput is one validated emailSimple input (D52-01..D52-07).
type emailInput struct {
	To, Cc, Bcc            []string
	Subject, Body          string
	Rich, Log              bool
	RecipientID, RelatedID string
	// TemplateID, when set, replaces Subject and Body with the merged
	// template (D79-06).
	TemplateID string
	// Attachments are normalized ContentVersion IDs, in input order, each
	// once (D79-11).
	Attachments []string
}

// actionError is one failed action input, written as an errors entry
// (D52-02).
type actionError struct{ StatusCode, Message string }

func (e *actionError) Error() string { return e.StatusCode + ": " + e.Message }

// emailMaxAddresses is the most addresses each of To, Cc and Bcc may hold.
const emailMaxAddresses = 150

// emailParam is one emailSimple input as described (D52-01). kind is how it
// is read: "string", "boolean" or "list" (a JSON array of strings).
type emailParam struct {
	name, label, typ, kind string
	maxOccurs              int
	description            string
}

// emailParams are the 20 inputs in describe order. The descriptions are
// SalesCompel's own text.
var emailParams = []emailParam{
	{"emailAddresses", "To Addresses", "STRING", "string", 1, "Comma-separated recipient addresses for the To line."},
	{"emailAddressesArray", "To Address Collection", "STRING", "list", emailMaxAddresses, "Recipient addresses for the To line, one per item."},
	{"ccRecipientAddressList", "CC Addresses", "STRING", "string", 1, "Comma-separated addresses for the CC line."},
	{"ccRecipientAddressCollection", "CC Address Collection", "STRING", "list", emailMaxAddresses, "Addresses for the CC line, one per item."},
	{"bccRecipientAddressList", "BCC Addresses", "STRING", "string", 1, "Comma-separated addresses for the BCC line."},
	{"bccRecipientAddressCollection", "BCC Address Collection", "STRING", "list", emailMaxAddresses, "Addresses for the BCC line, one per item."},
	{"senderType", "Sender Type", "STRING", "string", 1, "Who the email is from. Only CurrentUser is supported."},
	{"senderAddress", "Sender Address", "STRING", "string", 1, "The sender address for an org-wide sender. Not supported."},
	{"emailSubject", "Subject", "STRING", "string", 1, "The subject line."},
	{"emailBody", "Body", "TEXTAREA", "string", 1, "The message text."},
	{"sendRichBody", "HTML Body", "BOOLEAN", "boolean", 1, "Whether the body is HTML."},
	{"useLineBreaks", "Keep Line Breaks", "BOOLEAN", "boolean", 1, "Whether line breaks in an HTML body are kept."},
	{"emailTemplateId", "Email Template ID", "STRING", "string", 1, "An email template to merge for the recipient; the subject and body are then ignored."},
	{"attachmentId", "Attachment ID", "STRING", "string", 1, "ContentVersion IDs to attach, separated by commas."},
	{"attachmentIdCollection", "Attachment IDs", "STRING", "list", emailMaxAddresses, "ContentVersion IDs to attach, one per item."},
	{"recipientId", "Recipient ID", "STRING", "string", 1, "The contact or lead the email is logged against."},
	{"relatedRecordId", "Related Record ID", "ID", "string", 1, "The record the email is logged against."},
	{"logEmailOnSend", "Log Email", "BOOLEAN", "boolean", 1, "Whether the sent email is saved as an activity."},
	{"addThreadingTokenToBody", "Threading Token in Body", "BOOLEAN", "boolean", 1, "Whether a threading token is added to the body. Not supported."},
	{"addThreadingTokenToSubject", "Threading Token in Subject", "BOOLEAN", "boolean", 1, "Whether a threading token is added to the subject. Not supported."},
}

// emailValues holds the typed inputs that were present and not null.
type emailValues struct {
	str   map[string]string
	flag  map[string]bool
	lists map[string][]string
}

// parseEmailInput reads and validates one input in the observed order:
// types, sender type, unsupported features, subject, body, addresses.
func parseEmailInput(raw map[string]json.RawMessage) (emailInput, *actionError) {
	v := emailValues{map[string]string{}, map[string]bool{}, map[string][]string{}}
	for _, param := range emailParams {
		value, ok := raw[param.name]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			continue
		}
		var err error
		switch param.kind {
		case "string":
			var s string
			err = json.Unmarshal(value, &s)
			v.str[param.name] = s
		case "boolean":
			var b bool
			err = json.Unmarshal(value, &b)
			v.flag[param.name] = b
		case "list":
			var l []string
			err = json.Unmarshal(value, &l)
			v.lists[param.name] = l
		}
		if err != nil {
			expected := "string"
			if param.kind == "boolean" {
				expected = "boolean"
			}
			return emailInput{}, &actionError{"INVALID_ARGUMENT_TYPE", "Unexpected data type for " + param.name + ": expected " + expected}
		}
	}
	switch sender := v.str["senderType"]; sender {
	case "", "CurrentUser":
	case "DefaultWorkflowUser", "OrgWideEmailAddress":
		return emailInput{}, &actionError{"INVALID_ARGUMENT_TYPE", "Only the CurrentUser sender type is supported."}
	default:
		return emailInput{}, &actionError{"INVALID_ARGUMENT_TYPE", "Invalid sender type: " + sender}
	}
	if v.str["emailTemplateId"] != "" && v.str["recipientId"] == "" {
		return emailInput{}, &actionError{"REQUIRED_FIELD_MISSING", "Because you specified an Email Template ID, the Recipient ID parameter is required."}
	}
	attachments, refused := attachmentIDs(v.str["attachmentId"], v.lists["attachmentIdCollection"])
	if refused != nil {
		return emailInput{}, refused
	}
	if v.flag["addThreadingTokenToBody"] || v.flag["addThreadingTokenToSubject"] {
		return emailInput{}, &actionError{"INVALID_INPUT", "Email threading tokens aren't supported yet."}
	}
	in := emailInput{Subject: v.str["emailSubject"], Body: v.str["emailBody"], Rich: v.flag["sendRichBody"], Log: v.flag["logEmailOnSend"],
		RecipientID: v.str["recipientId"], RelatedID: v.str["relatedRecordId"], TemplateID: v.str["emailTemplateId"], Attachments: attachments}
	if in.TemplateID != "" {
		// D79-06: the template gives the subject and the parts.
		in.Subject, in.Body, in.Rich = "", "", false
	}
	if in.Subject == "" && in.TemplateID == "" {
		return emailInput{}, &actionError{"REQUIRED_FIELD_MISSING", "Because you didn't specify an Email Template ID, the Subject parameter is required."}
	}
	if in.Body == "" && in.TemplateID == "" {
		return emailInput{}, &actionError{"REQUIRED_FIELD_MISSING", "Because you didn't specify an Email Template ID, the Body parameter is required."}
	}
	// Review Focus 1: a line break in the subject would inject headers.
	if strings.ContainsAny(in.Subject, "\r\n") {
		return emailInput{}, &actionError{"INVALID_INPUT", "The email subject can't contain line breaks."}
	}
	in.To = addressList(v.str["emailAddresses"], v.lists["emailAddressesArray"])
	in.Cc = addressList(v.str["ccRecipientAddressList"], v.lists["ccRecipientAddressCollection"])
	in.Bcc = addressList(v.str["bccRecipientAddressList"], v.lists["bccRecipientAddressCollection"])
	if len(in.To) > emailMaxAddresses || len(in.Cc) > emailMaxAddresses || len(in.Bcc) > emailMaxAddresses {
		return emailInput{}, &actionError{"INVALID_INPUT", "You can send an email to at most 150 addresses in each of To, Cc and Bcc."}
	}
	// With a template the recipient's address may still join (D79-06).
	if len(in.To)+len(in.Cc)+len(in.Bcc) == 0 && in.TemplateID == "" {
		return emailInput{}, &actionError{"EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "0 recipients"}
	}
	var bad []string
	for _, list := range [][]string{in.To, in.Cc, in.Bcc} {
		for _, a := range list {
			if !bareAddress(a) {
				bad = append(bad, a)
			}
		}
	}
	if len(bad) > 0 {
		return emailInput{}, &actionError{"EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: " + strings.Join(bad, ",")}
	}
	return in, nil
}

// addressList splits a comma list, trims each address, drops empty ones and
// appends the collection's (D52-04).
func addressList(list string, collection []string) []string {
	var out []string
	for _, a := range append(strings.Split(list, ","), collection...) {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// emailAttachmentMax is the most files one input attaches (D79-12).
const emailAttachmentMax = 10

// attachmentIDs reads the attachment inputs: the comma list, then the
// collection, each ID trimmed, blanks dropped. Each must be a well-formed
// ContentVersion (068) ID; any other kind fails with O52's cross-reference
// error, as a missing one does later (D79-11). Duplicates attach once; more
// than 10 distinct IDs fail (D79-12).
func attachmentIDs(list string, collection []string) ([]string, *actionError) {
	var out []string
	seen := map[string]bool{}
	for _, id := range append(strings.Split(list, ","), collection...) {
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		n, err := recordid.Normalize("068", id)
		if err != nil {
			return nil, &actionError{"INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"}
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) > emailAttachmentMax {
		return nil, &actionError{"INVALID_INPUT", "You can attach at most 10 files."}
	}
	return out, nil
}

// bareAddress reports whether a is one plain address with no display name
// and no line break.
func bareAddress(a string) bool {
	if strings.ContainsAny(a, "\r\n") {
		return false
	}
	p, err := mail.ParseAddress(a)
	return err == nil && p.Name == "" && p.Address == a
}
