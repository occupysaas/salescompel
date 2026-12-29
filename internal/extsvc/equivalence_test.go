package extsvc

import (
	"slices"
	"sort"
	"testing"

	"salescompel/internal/openapi"
)

// greeterModel is the model of the External Services fixtures: the same API
// written in 3.0 (external-service.json and .yaml) and in 2.0
// (external-service-v2.json and .yaml), registered as Greeter with greet
// active.
func greeterModel() *Model {
	const g = "ExternalService__Greeter_greet_"
	return &Model{
		Server:     "",
		Properties: 5,
		Operations: []Operation{{
			Name: "greet", Method: "POST", Path: "/greeting", Active: true,
			Inputs: []Param{
				{Name: "X-Language", FlowName: "Xx2dLanguage", In: "header", Type: tString},
				{Name: "body", FlowName: "body", In: "body", Type: tObject(g + "IN_body"), Required: true},
			},
			Outputs: []Output{
				{Name: "responseCode", Type: tInteger},
				{Name: "200", Type: tObject(g + "OUT_200")},
			},
			RequestMedia:        []string{"application/json"},
			ResponseMedia:       []string{"application/json"},
			RequestMediaSource:  []string{"application/json"},
			ResponseMediaSource: []string{"application/json"},
		}},
		Types: map[string]*Type{
			g + "IN_body": {Name: g + "IN_body", Fields: []Field{
				{Name: "name", FlowName: "name", Type: tString},
				{Name: "tags", FlowName: "tags", Type: tList(tString)},
				{Name: "attributes", FlowName: "attributes", Type: tObject(g + "IN_body_attributes")},
			}},
			g + "IN_body_attributes": {Name: g + "IN_body_attributes", Map: ptr(tString)},
			g + "OUT_200": {Name: g + "OUT_200", Fields: []Field{
				{Name: "message", FlowName: "message", Type: tString},
			}},
		},
	}
}

// TestEquivalence checks that the same API in 2.0 and 3.0, each as JSON and
// as YAML, gives one model: operation names, inputs, outputs, types and
// media types. Warnings are not compared.
func TestEquivalence(t *testing.T) {
	t.Parallel()
	r := Registration{Name: "Greeter", NamedCredential: "Greeting", Active: map[string]bool{"greet": true}}
	want := render(greeterModel())
	for _, c := range []struct{ file, version, format string }{
		{"external-service.json", "3.0.3", "json"},
		{"external-service.yaml", "3.0.3", "yaml"},
		{"external-service-v2.json", "2.0", "json"},
		{"external-service-v2.yaml", "2.0", "yaml"},
	} {
		t.Run(c.file, func(t *testing.T) {
			t.Parallel()
			src := readFixture(t, c.file)
			if res := convertResult(t, src, nil); res.SourceVersion != c.version || res.SourceFormat != c.format {
				t.Fatalf("source %s %s, want %s %s", res.SourceVersion, res.SourceFormat, c.version, c.format)
			}
			if got := render(buildDoc(t, r, src)); got != want {
				t.Errorf("model\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// einsteinCompositions are the places of einstein-bot-v5.yaml that use
// oneOf, anyOf or allOf, which the conversion blocks.
var einsteinCompositions = []string{
	"/components/schemas/ChatMessageEnvelope/properties/message/oneOf",
	"/components/schemas/ChatMessageResponseEnvelope/properties/messages/items/oneOf",
	"/components/schemas/ObjectVariable/properties/value/allOf",
	"/components/schemas/ResponseEnvelope/properties/messages/items/oneOf",
	"/components/schemas/StaticContentMessage/properties/staticContent/anyOf",
	"/components/schemas/Variables/items/anyOf",
}

// TestEinsteinBot converts the official Einstein Bots document and builds its
// model: it is blocked only by composition, at each of its compositions, and
// the rest of it still gives a model.
func TestEinsteinBot(t *testing.T) {
	t.Parallel()
	res := convertResult(t, readFixture(t, "salesforce/einstein-bot-v5.yaml"), nil)
	m, built, err := Build(Registration{Name: "EinsteinBot", SourceVersion: res.SourceVersion}, res.Document)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if m == nil {
		t.Fatal("Build: no model and no error")
	}
	var pointers []string
	for _, b := range append(slices.Clone(res.Blockers), built...) {
		if b.Code != openapi.CodeComposition || !b.Document {
			t.Errorf("unexpected blocker %+v", b)
			continue
		}
		pointers = append(pointers, b.Pointer)
	}
	sort.Strings(pointers)
	if !slices.Equal(pointers, einsteinCompositions) {
		t.Errorf("composition blockers at\n%q\nwant\n%q", pointers, einsteinCompositions)
	}

	const e = "ExternalService__EinsteinBot_"
	want := []string{"getstatus", "establishChatSession", "continueChatSession", "endChatSession"}
	if got := opNames(m); !slices.Equal(got, want) {
		t.Fatalf("operations %q, want %q", got, want)
	}
	if m.Server != "" {
		t.Errorf("Server = %q, want the path of the first server, none", m.Server)
	}
	status := op(t, m, "getstatus")
	if status.Method != "GET" || status.Path != "/status" {
		t.Errorf("getstatus: %s %s", status.Method, status.Path)
	}
	sameType(t, "getstatus 200", output(t, status, "200").Type, tObject(e+"Status"))

	est := op(t, m, "establishChatSession")
	bot := input(t, est, "bot-id", "path")
	if bot.FlowName != "botx2did" || !bot.Required {
		t.Errorf("bot-id: flow %q required %t", bot.FlowName, bot.Required)
	}
	sameType(t, "bot-id", bot.Type, tString)
	if got := input(t, est, "X-Org-Id", "header").FlowName; got != "Xx2dOrgx2dId" {
		t.Errorf("X-Org-Id: flow %q", got)
	}
	body := input(t, est, "body", "body")
	sameType(t, "body", body.Type, tObject(e+"InitMessageEnvelope"))
	if !body.Required {
		t.Error("body is not required")
	}
	var outs []string
	for _, out := range est.Outputs {
		outs = append(outs, out.Name)
	}
	wantOuts := []string{"responseCode", "200", "400", "401", "403", "404", "422", "423", "429", "503", "default"}
	if !slices.Equal(outs, wantOuts) {
		t.Errorf("outputs %q, want %q", outs, wantOuts)
	}
	sameType(t, "200", output(t, est, "200").Type, tObject(e+"ResponseEnvelope"))
	sameType(t, "503", output(t, est, "503").Type, tObject(e+"Error"))
	sameType(t, "default", output(t, est, "default").Type, tObject(e+"Error"))

	reason := input(t, op(t, m, "endChatSession"), "X-Session-End-Reason", "header")
	sameType(t, "X-Session-End-Reason", reason.Type, tString)
	if !reason.Required {
		t.Error("X-Session-End-Reason is not required")
	}

	env := typ(t, m, e+"ResponseEnvelope")
	links := field(t, env, "_links")
	if links.FlowName != "x5flinks" || !links.Required {
		t.Errorf("_links: flow %q required %t", links.FlowName, links.Required)
	}
	sameType(t, "_links", links.Type, tObject(e+"Links"))
	sameType(t, "processedSequenceIds", field(t, env, "processedSequenceIds").Type, tList(tInteger))
	sameType(t, "metrics", field(t, env, "metrics").Type, tObject(e+"ResponseEnvelope_metrics"))
	if got := field(t, typ(t, m, e+"NormalizedEntity"), "type").FlowName; got != "z0type" {
		t.Errorf("NormalizedEntity.type: flow %q", got)
	}
	sameType(t, "confidenceScore", field(t, typ(t, m, e+"NormalizedEntity"), "confidenceScore").Type, tNumber)
	choices := field(t, typ(t, m, e+"ChoicesResponseMessage"), "choices")
	sameType(t, "choices", choices.Type, tList(tObject(e+"ChoicesResponseMessage_choices")))
	typ(t, m, e+"ChoicesResponseMessage_choices")
	sameType(t, "ListVariable.value", field(t, typ(t, m, e+"ListVariable"), "value").Type,
		tList(tObject(e+"ListVariable_value")))
}
