package platform

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// onMailer is a transport that reports itself enabled and sends nothing.
type onMailer struct{ mail.Disabled }

func (onMailer) Enabled() bool { return true }

// A flow's Send Email never carries a template or files (G71-15): the
// queued message would go out unmerged and without them. Activation refuses
// these inputs; the queue refuses them too, before it reads or reserves
// anything.
func TestFlowEmailRefusesTemplateAndAttachments(t *testing.T) {
	s := &Store{}
	s.SetMailer(onMailer{})
	p := Principal{Tenant: "t", User: "005000000000001AAA", Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{EmailSingle: true}})}
	base := map[string]string{"emailAddresses": "a@example.com", "emailSubject": "S", "emailBody": "B"}
	for name, extra := range map[string]map[string]string{
		"template":   {"emailTemplateId": "00X000000000001AAA", "recipientId": "003000000000001AAA"},
		"attachment": {"attachmentId": "068000000000001AAA"},
	} {
		in := map[string]json.RawMessage{}
		for k, v := range base {
			in[k], _ = json.Marshal(v)
		}
		for k, v := range extra {
			in[k], _ = json.Marshal(v)
		}
		err := s.QueueFlowEmail(t.Context(), nil, p, p, records.FlowEmail{Inputs: in}, time.Now())
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != 400 || ae.Code != "INVALID_INPUT" || ae.Message != errFlowEmailTemplate.Message {
			t.Fatal(name, err)
		}
	}
}
