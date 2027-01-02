package flow

import "strings"

// outboundAction is the actionType of an action that sends an outbound
// message. Its actionName is <Object>.<Name> or only <Name> (D98-14).
const outboundAction = "outboundMessage"

// The one input such an action takes, and the one value it can have: a message
// is about the record that started the flow.
const (
	messageInput  = "SObjectRowId"
	messageRecord = "$Record.Id"
)

// MessageCall is a compiled outbound message action. Both names are spelled as
// the catalog spells them; a compile without a catalog keeps them as written.
type MessageCall struct{ Object, Name string }

// MessageName is the name of the message of object that an action's name says,
// as <Name> or <Object>.<Name>. It is false when action names none of object.
func MessageName(object, action string) (string, bool) {
	of, name, qualified := strings.Cut(action, ".")
	if !qualified {
		return action, action != ""
	}
	if of == "" || !strings.EqualFold(of, object) || name == "" || strings.Contains(name, ".") {
		return "", false
	}
	return name, true
}

// outboundCall compiles an action that sends an outbound message. The message
// goes out for the record a save has written, so only a record-triggered flow
// that runs after the save has it. A before-save flow never reaches here
// (beforeElement).
func (c *compiler) outboundCall(e *xmlOption, n *Node) {
	a, t := n.Action, c.g.Trigger
	prefix := n.Name + " (Action) - "
	if t == nil || !t.AfterSave || c.g.IsProcess() || c.g.Schedule != nil {
		c.reason(e, CodeUnsupportedOption, prefix+"Outbound messages are only sent by record-triggered flows that run after the save")
		return
	}
	if a.Name == "" {
		c.invalid(e.at("actionName"), "actionName")
		return
	}
	object := t.Object
	if c.snap != nil {
		if o, err := c.snap.Object(object); err == nil {
			object = o.Name
		}
	}
	name, ok := MessageName(object, a.Name)
	if parts := strings.Split(a.Name, "."); !ok && len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		c.reason(e.at("actionName"), CodeUnsupportedOption, prefix+"The outbound message "+a.Name+" isn't of the triggering object "+object)
		return
	}
	if ok && c.snap != nil {
		name, ok = c.snap.OutboundMessage(object, name)
	}
	if !ok {
		c.reason(e.at("actionName"), CodeUnsupportedOption, prefix+"The outbound message "+a.Name+" doesn't exist on "+object+" or can't be sent")
		return
	}
	a.Message = &MessageCall{Object: object, Name: name}
	c.useMessage(a.Message)
	given := false
	for _, ch := range e.Children {
		switch ch.XMLName.Local {
		case "inputParameters":
			c.messageParameter(ch, prefix, a.Name, &given)
		case "outputParameters":
			c.reason(ch, CodeUnsupportedOption, prefix+"Outbound messages have no outputs")
		}
	}
}

// messageParameter checks one input of the action. Nothing of it is kept: the
// run sends the message for the flow's own record.
func (c *compiler) messageParameter(ch *xmlOption, prefix, action string, given *bool) {
	name := ch.field("name")
	switch {
	case name == "":
		c.invalid(ch, "input name")
		return
	case !strings.EqualFold(name, messageInput):
		c.reason(ch, CodeUnsupportedOption, prefix+"Outbound messages take no input "+name)
		return
	case *given:
		c.reason(ch, CodeUnsupportedOption, prefix+action+" sets the input "+messageInput+" twice")
		return
	}
	*given = true
	// A reference has the exact spelling everywhere else in a flow. Here its
	// one value is known, so it is accepted in any case.
	if v := ch.child("value"); v != nil {
		if ref := v.child("elementReference"); ref != nil && strings.EqualFold(strings.TrimSpace(ref.Text), messageRecord) {
			ref.Text = messageRecord
		}
	}
	found := len(c.diagnostics)
	op, _ := c.requiredOperand(ch, "value")
	// A value that can't be read has its own reason.
	if op.Ref != messageRecord && len(c.diagnostics) == found {
		c.reason(ch, CodeUnsupportedOption, prefix+messageInput+" must be "+messageRecord)
	}
}

// useMessage records a message an action sends. Without a catalog nothing is
// recorded, as in use.
func (c *compiler) useMessage(m *MessageCall) {
	if c.snap == nil {
		return
	}
	if c.g.Uses.Messages == nil {
		c.g.Uses.Messages = map[string]string{}
	}
	full := m.Object + "." + m.Name
	c.g.Uses.Messages[strings.ToLower(full)] = full
}
