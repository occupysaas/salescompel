package flow

import (
	"regexp"
	"strings"

	"salescompel/internal/formula"
)

// Index automatic subflows before compiling any consumer of their outputs.
func (c *compiler) declareCallOutputs(doc *xmlOption) {
	for _, e := range doc.Children {
		name := e.field("name")
		if (e.XMLName.Local != "subflows" && !c.processLaunch(e) && !c.declareService(e)) || c.g.Nodes[name] == nil || e.field("storeOutputAutomatically") != "true" {
			continue
		}
		if c.autoSubflows == nil {
			c.autoSubflows = map[string]bool{}
			c.g.Deferred = map[string]bool{}
		}
		c.autoSubflows[name] = true
	}
}

// Offer candidate merge references to the formula compiler. Its parser
// determines whether each candidate is a reference, quoted text or a comment.
// An output name may start with a digit, as an External Service's 200 or
// 2XX does (D105-06).
var formulaCallRef = regexp.MustCompile(`\{!\s*([A-Za-z_][A-Za-z_0-9]*)\.([A-Za-z0-9_]+)\s*\}`)

func (c *compiler) declareFormulaCallRefs(src string) {
	if len(c.autoSubflows) == 0 {
		return
	}
	for _, m := range formulaCallRef.FindAllStringSubmatch(src, -1) {
		for name := range c.autoSubflows {
			if strings.EqualFold(name, m[1]) {
				if op := c.services[name]; op != nil {
					c.declareServiceRef(name, m[2], op)
					break
				}
				c.formulaResources().types[strings.ToLower(name+"."+m[2])] = formula.TUnsupported
				break
			}
		}
	}
}

const emailRecipients = "emailAddresses emailAddressesArray ccRecipientAddressList ccRecipientAddressCollection bccRecipientAddressList bccRecipientAddressCollection recipientId"
const emailUnsupported = "emailTemplateId attachmentId attachmentIdCollection senderAddress addThreadingTokenToBody addThreadingTokenToSubject"
const emailOther = "senderType emailSubject emailBody sendRichBody useLineBreaks relatedRecordId logEmailOnSend"

func (c *compiler) call(e *xmlOption, n *Node) {
	auto := c.recordBool(e, "storeOutputAutomatically")
	n.Next = c.connector(e, "connector")
	if e.XMLName.Local == "actionCalls" {
		n.Fault = c.connector(e, "faultConnector")
		if model := e.child("flowTransactionModel"); model != nil && !listed("CurrentTransaction Automatic", e.field("flowTransactionModel")) {
			c.unsupported(model, "flowTransactionModel")
		}
	}
	if c.processLaunch(e) {
		if ch := e.child("faultConnector"); ch != nil {
			c.reason(ch, CodeUnsupportedOption, n.Name+" (Action) - A faultConnector isn't supported on a flow that a process launches: when that flow fails, the process fails")
		}
		n.Subflow = &SubflowOp{Flow: e.field("actionName"), Auto: auto, Launch: true}
		if n.Subflow.Flow == "" {
			c.invalid(e.at("actionName"), "actionName")
		}
	} else if n.Kind == "actionCalls" {
		n.Action = &ActionOp{Type: e.field("actionType"), Name: e.field("actionName"), Auto: auto}
		if n.Action.Type == serviceAction {
			c.serviceCall(e, n)
			return
		}
		if n.Action.Type == outboundAction {
			c.outboundCall(e, n)
			return
		}
		if n.Action.Type != "emailSimple" || n.Action.Name != "emailSimple" {
			unsupported := n.Action.Type
			if unsupported == "emailSimple" {
				unsupported = n.Action.Name
			}
			c.reason(e, CodeUnsupportedOption, unsupported+" actions aren't supported in flows yet")
			return
		}
	} else {
		n.Subflow = &SubflowOp{Flow: e.field("flowName"), Auto: auto}
		if n.Subflow.Flow == "" {
			c.invalid(e.at("flowName"), "flowName")
		}
	}
	email := n.Action != nil
	var inputs []CallParam
	var outputs []CallOutput
	recipient := false
	for _, ch := range e.Children {
		name := ch.field("name")
		switch ch.XMLName.Local {
		case "inputAssignments", "inputParameters":
			if name == "" {
				c.invalid(ch, "input name")
				continue
			}
			if email {
				switch {
				case listed(emailRecipients, name):
					recipient = true
				case listed(emailUnsupported, name):
					c.unsupported(ch, name)
					continue
				case !listed(emailOther, name):
					continue
				}
			}
			op, _ := c.requiredOperand(ch, "value")
			if email && name == "senderType" && op.Literal != nil {
				v := ch.child("value")
				if v.child("stringValue") == nil || v.child("stringValue").Text != "CurrentUser" {
					c.unsupported(ch, name)
				}
			}
			inputs = append(inputs, CallParam{name, op})
		case "outputAssignments", "outputParameters":
			if name == "" {
				c.invalid(ch, "output name")
			}
			target := ch.field("assignToReference")
			c.reference(ch.at("assignToReference"), target, true)
			outputs = append(outputs, CallOutput{name, target})
		}
	}
	if email {
		n.Action.Inputs, n.Action.Outputs = inputs, outputs
		if !recipient {
			c.reason(e, CodeUnsupportedOption, n.Name+" (Action) - Provide at least one email recipient.")
		}
	} else {
		n.Subflow.Inputs, n.Subflow.Outputs = inputs, outputs
	}
}

// EmailInputNames returns the emailSimple inputs recognized during activation.
func EmailInputNames() []string {
	return strings.Fields(emailRecipients + " " + emailUnsupported + " " + emailOther)
}
