package workflow

import "testing"

func TestMessageChange(t *testing.T) {
	t.Parallel()
	base := OutboundMessage{Name: "Sent", Endpoint: "https://example.com/a", User: "sender@example.com", APIVersion: "65.0", Fields: []string{"Name", "Phone"}}
	for name, tc := range map[string]struct {
		change func(m *OutboundMessage)
		want   string
	}{
		"nothing":            {func(*OutboundMessage) {}, ""},
		"name in other case": {func(m *OutboundMessage) { m.Name = "SENT" }, ""},
		"fields in another order and case, with Id": {func(m *OutboundMessage) { m.Fields = []string{"id", "PHONE", "name"} }, ""},
		"user in other case":                        {func(m *OutboundMessage) { m.User = "Sender@Example.com" }, ""},
		"what the envelope doesn't show": {func(m *OutboundMessage) {
			m.Label, m.Description, m.IncludeSession, m.DeadLetter, m.Protected = "x", "y", true, true, true
		}, ""},
		"API version":    {func(m *OutboundMessage) { m.APIVersion = "66.0" }, ""},
		"endpoint":       {func(m *OutboundMessage) { m.Endpoint = "https://example.com/b" }, "The endpoint changed"},
		"endpoint case":  {func(m *OutboundMessage) { m.Endpoint = "https://example.com/A" }, "The endpoint changed"},
		"one field more": {func(m *OutboundMessage) { m.Fields = []string{"Name", "Phone", "Fax"} }, "The fields changed"},
		"one field less": {func(m *OutboundMessage) { m.Fields = []string{"Name"} }, "The fields changed"},
		"another field":  {func(m *OutboundMessage) { m.Fields = []string{"Name", "Fax"} }, "The fields changed"},
		"another user":   {func(m *OutboundMessage) { m.User = "other@example.com" }, "The user to send as changed"},
		"all three": {func(m *OutboundMessage) {
			m.Endpoint, m.User, m.Fields = "https://example.com/b", "other@example.com", nil
		},
			"The endpoint and the fields and the user to send as changed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := base
			tc.change(&is)
			old := Set{Messages: map[string]OutboundMessage{base.Name: base}}
			file := Set{Messages: map[string]OutboundMessage{is.Name: is}}
			if got := MessageChange(old, file, is.Name); got != tc.want {
				t.Errorf("MessageChange = %q, want %q", got, tc.want)
			}
		})
	}

	file := Set{Messages: map[string]OutboundMessage{base.Name: base}}
	for name, old := range map[string]Set{
		"unreadable": {Messages: map[string]OutboundMessage{base.Name: {Name: base.Name, Invalid: true}}},
		"missing":    {},
	} {
		if got := MessageChange(old, file, base.Name); got != "The stored message can't be read" {
			t.Errorf("%s: MessageChange = %q", name, got)
		}
	}
}
