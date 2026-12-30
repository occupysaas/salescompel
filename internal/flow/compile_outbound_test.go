package flow

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

const outConnector = "<connector><targetReference>Send</targetReference></connector>"

var outID = svcIn("SObjectRowId", xRef("$Record.Id"))

func outCall(action, body string) string {
	return "<actionCalls><name>Send</name><actionName>" + action + "</actionName><actionType>outboundMessage</actionType>" + body + "</actionCalls>"
}

// outboundCatalog has Accounts with the messages Order_Sent and Other.
func outboundCatalog(t *testing.T) *metadata.Snapshot {
	snap := scheduleCatalog(t)
	registerForTest(t, "actionCalls")
	snap.OutboundMessages = map[string]map[string]string{"account": {"order_sent": "Order_Sent", "other": "Other"}}
	return snap
}

func TestOutboundMessageCompiles(t *testing.T) {
	snap := outboundCatalog(t)
	path := func(xml string) string { return strings.ReplaceAll(xml, ">Edit<", ">Send<") }
	for _, tc := range []struct{ name, start, action, body string }{
		{"with the object", outConnector, "Account.Order_Sent", outID},
		{"without the object", outConnector, "Order_Sent", outID},
		{"in another case", outConnector, "aCCOUNT.oRDER_sENT", svcIn("sobjectrowid", xRef("$record.ID"))},
		{"without an input", outConnector, "order_sent", ""},
		{"on a scheduled path", path(timedPath), "Order_Sent", outID},
		{"on an asynchronous path", path(asyncPath), "Order_Sent", outID},
	} {
		content := afterXML("Create", tc.start, outCall(tc.action, tc.body))
		g, r := Compile(snap, content)
		if !r.Supported {
			t.Errorf("%s: %+v", tc.name, r)
			continue
		}
		a := g.Nodes["Send"].Action
		if a.Message == nil || *a.Message != (MessageCall{"Account", "Order_Sent"}) || a.Inputs != nil || a.Outputs != nil || g.Callouts {
			t.Errorf("%s: %+v", tc.name, a)
		}
		if len(g.Uses.Messages) != 1 || g.Uses.Messages["account.order_sent"] != "Account.Order_Sent" {
			t.Errorf("%s uses %v", tc.name, g.Uses.Messages)
		}
		// The catalog only adds reasons: Activate relies on it.
		if bare := Check(content); !bare.Supported {
			t.Errorf("%s without a catalog: %+v", tc.name, bare)
		}
	}
	// Without a catalog the names stay as written.
	g, r := Compile(nil, afterXML("Create", outConnector, outCall("account.No_Such", outID)))
	if !r.Supported || *g.Nodes["Send"].Action.Message != (MessageCall{"Account", "No_Such"}) || g.Uses.Messages != nil {
		t.Fatal(g, r)
	}
}

func TestOutboundMessageRefusals(t *testing.T) {
	snap := outboundCatalog(t)
	registerTypeForTest(t, "Flow", "")
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordBeforeDelete")
	variable := "<variables><name>v</name><dataType>String</dataType></variables>"
	after := func(call string) []byte { return afterXML("Create", outConnector, variable+call) }
	const place = "Outbound messages are only sent by record-triggered flows that run after the save"
	for _, tc := range []struct {
		name          string
		xml           []byte
		code, message string
	}{
		{"another object", after(outCall("Contact.Order_Sent", outID)), CodeUnsupportedOption, "The outbound message Contact.Order_Sent isn't of the triggering object Account"},
		{"unknown", after(outCall("Account.Missing", outID)), CodeUnsupportedOption, "The outbound message Account.Missing doesn't exist on Account or can't be sent"},
		{"unknown without its object", after(outCall("Missing", outID)), CodeUnsupportedOption, "The outbound message Missing doesn't exist on Account or can't be sent"},
		{"two dots", after(outCall("Account.Order_Sent.x", outID)), CodeUnsupportedOption, "The outbound message Account.Order_Sent.x doesn't exist on Account or can't be sent"},
		{"an empty object", after(outCall(".Order_Sent", outID)), CodeUnsupportedOption, "The outbound message .Order_Sent doesn't exist"},
		{"an empty name", after(outCall("Account.", outID)), CodeUnsupportedOption, "The outbound message Account. doesn't exist"},
		{"no name", after(outCall("", outID)), CodeInvalidReference, "actionName"},
		{"another input", after(outCall("Order_Sent", outID+svcIn("Note", xStr("x")))), CodeUnsupportedOption, "Outbound messages take no input Note"},
		{"an input without a name", after(outCall("Order_Sent", svcIn("", xRef("$Record.Id")))), CodeInvalidReference, "input name"},
		{"the id from a variable", after(outCall("Order_Sent", svcIn("SObjectRowId", xRef("v")))), CodeUnsupportedOption, "SObjectRowId must be $Record.Id"},
		{"another field", after(outCall("Order_Sent", svcIn("SObjectRowId", xRef("$Record.Name")))), CodeUnsupportedOption, "SObjectRowId must be $Record.Id"},
		{"a fixed id", after(outCall("Order_Sent", svcIn("SObjectRowId", xStr("001000000000001AAA")))), CodeUnsupportedOption, "SObjectRowId must be $Record.Id"},
		{"an unknown reference", after(outCall("Order_Sent", svcIn("SObjectRowId", xRef("$Record.Missing")))), CodeInvalidReference, "$Record.Missing"},
		{"the id twice", after(outCall("Order_Sent", outID+svcIn("sObjectRowId", xRef("$Record.Id")))), CodeUnsupportedOption, "sets the input SObjectRowId twice"},
		{"an output", after(outCall("Order_Sent", outID+svcOut("Result", "v"))), CodeUnsupportedOption, "Outbound messages have no outputs"},
		{"before the save", beforeXML("Create", "", outCall("Order_Sent", outID)), CodeUnsupportedOption, "actionCalls isn't supported in before-save flows"},
		{"before a delete", deleteXML(outConnector, outCall("Order_Sent", outID)), CodeUnsupportedOption, place},
		{"autolaunched", []byte("<Flow><processType>AutoLaunchedFlow</processType><start>" + outConnector + "</start>" + outCall("Account.Order_Sent", "") + "</Flow>"), CodeUnsupportedOption, place},
		{"in a screen flow", []byte("<Flow><processType>Flow</processType><start>" + outConnector + "</start>" + outCall("Account.Order_Sent", "") + "</Flow>"), CodeUnsupportedOption, place},
		{"on a schedule", scheduleXML("Daily", "<object>Account</object>"+outConnector, outCall("Order_Sent", outID)), CodeUnsupportedOption, place},
	} {
		g, r := Compile(snap, tc.xml)
		if g != nil || len(r.Reasons) != 1 {
			t.Errorf("%s: %+v", tc.name, r)
			continue
		}
		if got := r.Reasons[0]; got.Element != "actionCalls" || got.Name != "Send" || got.Code != tc.code || !strings.Contains(got.Message, tc.message) {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestOutboundMessageRefusedInProcess(t *testing.T) {
	snap := processCatalog(t)
	snap.OutboundMessages = map[string]map[string]string{"account": {"order_sent": "Order_Sent"}}
	element := outCall("Account.Order_Sent", "")
	want := Reason{"actionCalls", "Send", CodeUnsupportedOption, "Send (Action) - Outbound messages are only sent by record-triggered flows that run after the save"}
	for name, file := range map[string]string{
		"record change": pbFile("onAllChanges", "now", "before", pbStart, pbFirst+element, false),
		"invocable":     strings.Replace(pbFile("onAllChanges", "now", "before", pbStart, pbFirst+element, false), "<processType>Workflow<", "<processType>InvocableProcess<", 1),
	} {
		if _, r := Compile(snap, []byte(file)); !slices.Contains(r.Reasons, want) {
			t.Errorf("%s: %+v", name, r.Reasons)
		}
	}
}

func TestOutboundMessageFingerprint(t *testing.T) {
	snap := outboundCatalog(t)
	sum := func(action string) [32]byte {
		t.Helper()
		g, r := Compile(snap, afterXML("Create", outConnector, outCall(action, outID)))
		if !r.Supported {
			t.Fatal(action, r)
		}
		return g.Fingerprint()
	}
	sent := sum("Order_Sent")
	if sum("account.ORDER_SENT") != sent {
		t.Error("the same message gives another fingerprint")
	}
	if sum("Other") == sent {
		t.Error("another message gives the same fingerprint")
	}
	g := Graph{Uses: Uses{Objects: map[string]*ObjectUse{"account": {Name: "Account"}}}}
	bare := g.Fingerprint()
	if g.Uses.Messages = map[string]string{}; g.Fingerprint() != bare {
		t.Error("a graph without messages has another fingerprint than before")
	}
}

func TestMessageName(t *testing.T) {
	t.Parallel()
	for action, want := range map[string]string{
		"Sent": "Sent", "Account.Sent": "Sent", "ACCOUNT.sent": "sent",
		"": "", ".": "", ".Sent": "", "Account.": "", "Contact.Sent": "", "Account.Sent.x": "", "a.Account.Sent": "",
	} {
		if got, ok := MessageName("Account", action); got != want || ok != (want != "") {
			t.Errorf("%q: %q %t, want %q", action, got, ok, want)
		}
	}
}
