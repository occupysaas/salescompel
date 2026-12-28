package flow

import (
	"strings"
	"unicode/utf8"
)

const (
	msgCustomErrorPlace     = "Custom Error runs only in before-save and after-save flows."
	msgCustomErrorScheduled = "Custom Error isn't supported on scheduled paths."
	maxCustomErrorRunes     = 255
)

// customErrorAllowed reports whether this flow may hold a Custom Error element.
// Only flows that run on a save (before-save and after-save) may. A
// before-delete flow may not yet (G87-06).
func (c *compiler) customErrorAllowed() bool {
	return c.g.Trigger != nil && !c.g.Trigger.BeforeDelete
}

// customErrors checks a Custom Error element and stores its messages on the node.
func (c *compiler) customErrors(e *xmlOption) {
	c.element = e
	c.schema(e, schemas["customErrors"])
	c.element = e
	name := e.field("name")
	prefix := "The Custom Error element " + name
	var msgs []CustomMessage
	count, empty := 0, false
	window := false
	seen := map[string]bool{}
	for _, ch := range e.Children {
		if ch.XMLName.Local != "customErrorMessages" {
			continue
		}
		count++
		text := ch.child("errorMessage")
		if text == nil || strings.TrimSpace(text.Text) == "" {
			empty = true
			continue
		}
		if utf8.RuneCountInString(text.Text) > maxCustomErrorRunes {
			c.reason(text, CodeUnsupportedOption, prefix+" has a message longer than 255 characters.")
		}
		msg := CustomMessage{Text: c.parts(text)}
		switch flag := ch.field("isFieldError"); flag {
		case "", "false":
			if window {
				c.reason(ch, CodeUnsupportedOption, prefix+" has more than one window message.")
				continue
			}
			window = true
		case "true":
			field, ok := c.customErrorField(ch, prefix)
			if !ok {
				continue
			}
			key := strings.ToLower(field)
			if seen[key] {
				c.reason(ch.at("fieldSelection"), CodeUnsupportedOption, prefix+" has more than one message on "+field+".")
				continue
			}
			seen[key] = true
			msg.Field = field
		default:
			c.unsupported(ch.at("isFieldError"), flag)
			continue
		}
		msgs = append(msgs, msg)
	}
	if count == 0 || empty {
		c.reason(e, CodeInvalidReference, prefix+" has no error message.")
	}
	n := c.g.Nodes[name]
	if n == nil {
		return
	}
	n.CustomErrors = msgs
	// The interview ends at the element, so its connector is checked but never followed.
	n.Next = c.connector(e, "connector")
}

// customErrorField resolves a field message's fieldSelection on the triggering
// object, in the catalog's case when a snapshot is given.
func (c *compiler) customErrorField(ch *xmlOption, prefix string) (string, bool) {
	field := ch.field("fieldSelection")
	if field == "" {
		c.invalid(ch.at("fieldSelection"), "fieldSelection")
		return "", false
	}
	if c.snap == nil || c.g.Trigger == nil {
		return field, true
	}
	f, err := c.snap.Field(c.g.Trigger.Object, field)
	if err != nil {
		c.invalid(ch.at("fieldSelection"), field)
		return "", false
	}
	c.use(c.g.Trigger.Object, f.Name)
	if len(f.Options.Components) > 0 {
		c.reason(ch.at("fieldSelection"), CodeUnsupportedOption, prefix+" can't show a message on the compound field "+f.Name+".")
		return "", false
	}
	return f.Name, true
}
