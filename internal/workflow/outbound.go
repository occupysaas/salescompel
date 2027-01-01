package workflow

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"salescompel/internal/fieldtype"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

const outboundKind = "OutboundMessage"

// OutboundMessage is the content of one outboundMessages element.
type OutboundMessage struct {
	Name, Label, Description, Endpoint, User, APIVersion string
	Fields                                               []string
	IncludeSession, DeadLetter, Protected                bool
	// Invalid marks an element that could not be read. Only Name is set then.
	Invalid bool
}

// parseOutbound reads one element, from a file or from a stored row. An
// unreadable one is marked and not refused, because a stored one must not hide
// the object's other actions; CheckOutbound reports it. The caller's name is
// kept as it is, because Others lists the message under the same one.
func parseOutbound(name, source string) OutboundMessage {
	invalid := OutboundMessage{Name: name, Invalid: true}
	root, err := mdapi.ParseTree(name, []byte(source))
	if err != nil || root.Name != "outboundMessages" {
		return invalid
	}
	m := OutboundMessage{Name: name}
	seen := map[string]bool{}
	for _, c := range root.Children {
		value, ok := strings.TrimSpace(c.Text), true
		switch c.Name {
		case "fields":
			m.Fields = append(m.Fields, value)
			continue
		case "fullName":
		case "name":
			m.Label = value
		case "description":
			m.Description = value
		case "endpointUrl":
			m.Endpoint = value
		case "integrationUser":
			m.User = value
		case "apiVersion":
			m.APIVersion = value
		case "includeSessionId":
			m.IncludeSession, ok = parseBool(value)
		case "useDeadLetterQueue":
			m.DeadLetter, ok = parseBool(value)
		case "protected":
			m.Protected, ok = parseBool(value)
		default:
			continue
		}
		if !ok || seen[c.Name] {
			return invalid
		}
		seen[c.Name] = true
	}
	return m
}

// parseBool accepts the four spellings of an XML Schema boolean.
func parseBool(s string) (on, ok bool) {
	switch s {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	}
	return false, false
}

// Codes of the problems that keep an outbound message from being sent.
const (
	OutboundIncomplete       = "outbound-incomplete"
	OutboundFieldUnsupported = "outbound-field-unsupported"
)

// OutboundProblem is one reason why a message can't be sent. Message never
// holds the endpoint URL, which can carry a token.
type OutboundProblem struct{ Code, Message string }

var apiVersionPattern = regexp.MustCompile(`^[0-9]+(\.0)?$`)

// standardName is the lower-case form of a field name without a suffix such as
// __c.
var standardName = regexp.MustCompile(`^[a-z]([a-z0-9]|_[a-z0-9])*$`)

// CheckOutbound reports every problem of a message, in the order of its
// settings and then of its fields. The message runs only without one. A field
// that the snapshot only stores (an encrypted one, for example) exists on the
// object but has no value to send. A standard field that the object lacks here
// counts the same: Salesforce may have it, so it must not refuse the file.
func CheckOutbound(snap *metadata.Snapshot, object metadata.Object, m OutboundMessage) (runs bool, problems []OutboundProblem) {
	add := func(code, format string, args ...any) {
		problems = append(problems, OutboundProblem{code, fmt.Sprintf(format, args...)})
	}
	if m.Invalid {
		// Its settings are unknown, so nothing can be said about each of them.
		add(OutboundIncomplete, "The definition of the message can't be read")
		return false, problems
	}
	if m.Label == "" {
		add(OutboundIncomplete, "The message has no name")
	}
	if m.User == "" {
		add(OutboundIncomplete, "The message has no user to send as")
	}
	for _, text := range endpointProblems(m.Endpoint) {
		add(OutboundIncomplete, "%s", text)
	}
	if m.APIVersion == "" {
		add(OutboundIncomplete, "The message has no API version")
	} else if !apiVersionPattern.MatchString(m.APIVersion) {
		add(OutboundIncomplete, "The API version must be a whole number, such as 65.0")
	}
	listed := map[string]int{}
	for _, name := range m.Fields {
		key := strings.ToLower(name)
		listed[key]++
		if listed[key] > 1 {
			if listed[key] == 2 {
				add(OutboundIncomplete, "The field %q is listed more than once", name)
			}
			continue
		}
		if key == "id" {
			continue // Every object has it, and it is always sent.
		}
		f, ok := outboundField(object, name)
		switch {
		case !ok && !standardName.MatchString(key) && !slices.ContainsFunc(snap.Stored, func(s metadata.StoredField) bool {
			return strings.EqualFold(s.Object, object.Name) && strings.EqualFold(s.Name, name)
		}):
			add(OutboundIncomplete, "The field %q does not exist on %s", name, object.Name)
		case !ok || !sendable(f):
			add(OutboundFieldUnsupported, "The field %q can't be sent", name)
		}
	}
	return len(problems) == 0, problems
}

// endpointProblems describes the problems without quoting any part of the URL.
// The error of url.Parse is left out because it quotes the URL.
func endpointProblems(endpoint string) []string {
	if endpoint == "" {
		return []string{"The message has no endpoint URL"}
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return []string{"The endpoint must be an absolute http or https URL with a host"}
	}
	var out []string
	if u.User != nil {
		out = append(out, "The endpoint URL must not hold a user name or password")
	}
	if strings.Contains(endpoint, "#") { // Parse drops an empty fragment.
		out = append(out, "The endpoint URL must not hold a fragment")
	}
	if !portAllowed(u.Scheme, u.Port()) {
		out = append(out, "The endpoint port must be 80 for http, 443 for https, or from 1024 to 65535")
	}
	return out
}

func portAllowed(scheme, port string) bool {
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return false
	}
	return n >= 1024 && n <= 65535 || scheme == "http" && n == 80 || scheme == "https" && n == 443
}

// outboundField also finds an object's file content, which its Fields leave out.
func outboundField(object metadata.Object, name string) (metadata.Field, bool) {
	for _, f := range object.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	f, ok := metadata.BlobField(object.Name)
	return f, ok && strings.EqualFold(f.Name, name)
}

// sendable looks at the described type too: file content has no Kind.
func sendable(f metadata.Field) bool {
	switch f.Kind() {
	case fieldtype.Address, fieldtype.Geolocation, fieldtype.EncryptedText:
		return false
	}
	switch f.Type {
	case "address", "location", "base64", "encryptedstring":
		return false
	}
	return true
}
