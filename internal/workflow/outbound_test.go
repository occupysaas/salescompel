package workflow

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

const orderSent = `<outboundMessages><fullName>Order_Sent</fullName><apiVersion> 65.0 </apiVersion>` +
	`<description>Tells the warehouse</description><endpointUrl>
  https://example.com/hook?a=1&amp;b=2
 </endpointUrl><fields>Id</fields><fields> Name </fields><includeSessionId>true</includeSessionId>` +
	`<integrationUser>sender@example.com</integrationUser><name>Order sent</name><protected> 1 </protected>` +
	`<useDeadLetterQueue>true</useDeadLetterQueue></outboundMessages>`

func orderSentMessage() OutboundMessage {
	return OutboundMessage{Name: "Order_Sent", Label: "Order sent", Description: "Tells the warehouse",
		Endpoint: "https://example.com/hook?a=1&b=2", User: "sender@example.com", APIVersion: "65.0",
		Fields: []string{"Id", "Name"}, IncludeSession: true, DeadLetter: true, Protected: true}
}

func parseFile(t *testing.T, elements string) Set {
	t.Helper()
	s, err := Parse("Account", []byte(`<Workflow xmlns="http://soap.sforce.com/2006/04/metadata">`+elements+`</Workflow>`))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// row is what readSet returns for the outbound messages of a parsed file.
func row(t *testing.T, s Set) []byte {
	t.Helper()
	sources := map[string]string{}
	for name := range s.Messages {
		sources[name] = s.sources["OutboundMessage:"+name]
	}
	raw, err := json.Marshal(map[string]any{"Object": s.Object, "Rules": nil, "Updates": map[string]any{},
		"Tasks": map[string]any{}, "Others": s.Others, "MessageSources": sources})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestOutboundFileAndRow(t *testing.T) {
	t.Parallel()
	prefixed := strings.NewReplacer("</", "</m:", "<", "<m:").Replace(orderSent)
	for name, tc := range map[string]struct {
		file string
		want OutboundMessage
	}{
		"every field": {`<Workflow xmlns="http://soap.sforce.com/2006/04/metadata">` + orderSent + `</Workflow>`, orderSentMessage()},
		"prefix":      {`<m:Workflow xmlns:m="http://soap.sforce.com/2006/04/metadata">` + prefixed + `</m:Workflow>`, orderSentMessage()},
		"own namespace": {`<Workflow><x:outboundMessages xmlns:x="urn:x"><x:fullName>A</x:fullName><x:name>B</x:name></x:outboundMessages></Workflow>`,
			OutboundMessage{Name: "A", Label: "B"}},
		"only a name": {`<Workflow><outboundMessages><fullName>A</fullName></outboundMessages></Workflow>`, OutboundMessage{Name: "A"}},
		"false": {`<Workflow><outboundMessages><fullName>A</fullName><includeSessionId>false</includeSessionId><protected>0</protected></outboundMessages></Workflow>`,
			OutboundMessage{Name: "A"}},
		"unknown elements": {`<Workflow><outboundMessages><fullName>A</fullName><other>1</other><other>2</other></outboundMessages></Workflow>`,
			OutboundMessage{Name: "A"}},
		"invalid": {`<Workflow><outboundMessages><fullName>A</fullName><protected>yes</protected></outboundMessages></Workflow>`,
			OutboundMessage{Name: "A", Invalid: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, err := Parse("Account", []byte(tc.file))
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]OutboundMessage{tc.want.Name: tc.want}
			if !reflect.DeepEqual(s.Messages, want) {
				t.Errorf("file: got %+v, want %+v", s.Messages, want)
			}
			if o := s.Others["OutboundMessage:"+tc.want.Name]; len(s.Others) != 1 || o != (Other{"OutboundMessage", tc.want.Name}) {
				t.Errorf("others: %+v", s.Others)
			}
			loaded, err := decode(row(t, s))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(loaded.Messages, want) {
				t.Errorf("row: got %+v, want %+v", loaded.Messages, want)
			}
		})
	}
}

func TestOutboundUnreadableElement(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"boolean word":       "<includeSessionId>yes</includeSessionId>",
		"boolean upper case": "<useDeadLetterQueue>TRUE</useDeadLetterQueue>",
		"empty boolean":      "<protected/>",
	}
	for _, tag := range []string{"name", "description", "endpointUrl", "integrationUser", "apiVersion"} {
		cases["repeated "+tag] = "<" + tag + ">1</" + tag + "><" + tag + ">1</" + tag + ">"
	}
	for _, tag := range []string{"includeSessionId", "useDeadLetterQueue", "protected"} {
		cases["repeated "+tag] = "<" + tag + ">true</" + tag + "><" + tag + ">true</" + tag + ">"
	}
	want := OutboundMessage{Name: "A", Invalid: true}
	for name, content := range cases {
		s := parseFile(t, "<outboundMessages><fullName>A</fullName>"+content+"</outboundMessages>"+orderSent)
		if !reflect.DeepEqual(s.Messages["A"], want) {
			t.Errorf("%s: got %+v", name, s.Messages["A"])
		}
		if !reflect.DeepEqual(s.Messages["Order_Sent"], orderSentMessage()) {
			t.Errorf("%s: the other message is %+v", name, s.Messages["Order_Sent"])
		}
	}
}

func TestOutboundUnreadableRow(t *testing.T) {
	t.Parallel()
	sources := map[string]string{
		"Order_Sent": orderSent,
		"Cut":        "<outboundMessages><fullName>Cut</fullName>",
		"Empty":      "",
		"Two":        orderSent + orderSent,
		"Alert":      "<alerts><fullName>Alert</fullName></alerts>",
	}
	raw, err := json.Marshal(map[string]any{"Object": "Account", "MessageSources": sources,
		"Rules": []any{map[string]any{"Name": "Rule"}}, "Updates": map[string]any{"Next": map[string]any{"Name": "Next"}}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]OutboundMessage{"Order_Sent": orderSentMessage()}
	for _, name := range []string{"Cut", "Empty", "Two", "Alert"} {
		want[name] = OutboundMessage{Name: name, Invalid: true}
	}
	if !reflect.DeepEqual(s.Messages, want) {
		t.Errorf("messages: got %+v, want %+v", s.Messages, want)
	}
	if s.Object != "Account" || len(s.Rules) != 1 || s.Rules[0].Name != "Rule" || s.Updates["Next"].Name != "Next" {
		t.Errorf("rest of the set: %+v", s)
	}
	if _, err = decode([]byte("{")); err == nil {
		t.Error("decoded broken JSON")
	}
}

func TestMergedOutboundMessages(t *testing.T) {
	t.Parallel()
	old := parseFile(t, orderSent+`<outboundMessages><fullName>Kept</fullName><name>Stored</name></outboundMessages>`)
	file := parseFile(t, `<outboundMessages><fullName>ORDER_SENT</fullName><name>New</name></outboundMessages>`)
	s, err := Merged(old, file)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]OutboundMessage{"Kept": {Name: "Kept", Label: "Stored"}, "ORDER_SENT": {Name: "ORDER_SENT", Label: "New"}}; !reflect.DeepEqual(s.Messages, want) {
		t.Errorf("messages: got %+v, want %+v", s.Messages, want)
	}
	if want := map[string]Other{"OutboundMessage:Kept": {"OutboundMessage", "Kept"}, "OutboundMessage:ORDER_SENT": {"OutboundMessage", "ORDER_SENT"}}; !reflect.DeepEqual(s.Others, want) {
		t.Errorf("others: got %+v, want %+v", s.Others, want)
	}

	// Without its content a message must not keep the stored one's.
	s, err = Merged(old, Set{Object: "Account", Others: map[string]Other{"OutboundMessage:Kept": {"OutboundMessage", "Kept"}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := (OutboundMessage{Name: "Kept", Invalid: true}); !reflect.DeepEqual(s.Messages["Kept"], want) {
		t.Errorf("message without content: got %+v", s.Messages["Kept"])
	}
}

// outboundObject is an Attachment because its Body is the only kind of field
// that is described outside Fields.
func outboundObject() metadata.Object {
	field := func(name, typ string, kind fieldtype.Kind) metadata.Field {
		return metadata.Field{Name: name, Type: typ, Options: metadata.Options{Kind: kind}}
	}
	return metadata.Object{Name: "Attachment", Fields: []metadata.Field{
		field("Id", "id", fieldtype.Id), field("Name", "string", fieldtype.Text),
		field("Site__c", "address", fieldtype.Address), field("Place__c", "location", fieldtype.Geolocation),
		field("Secret__c", "encryptedstring", fieldtype.EncryptedText), field("Data__c", "base64", ""),
	}}
}

// outboundSnapshot stores fields that the catalog keeps out of Object.Fields.
func outboundSnapshot() *metadata.Snapshot {
	return &metadata.Snapshot{Stored: []metadata.StoredField{
		{Object: outboundObject().Name, Name: "Cipher__c", Kind: "EncryptedText"},
		{Object: outboundObject().Name, Name: "Total__c", Kind: "Formula"},
		{Object: "Elsewhere__c", Name: "Other__c", Kind: "EncryptedText"},
	}}
}

func TestCheckOutbound(t *testing.T) {
	t.Parallel()
	const incomplete, unsupported = "outbound-incomplete", "outbound-field-unsupported"
	endpoint := func(v string) func(*OutboundMessage) { return func(m *OutboundMessage) { m.Endpoint = v } }
	version := func(v string) func(*OutboundMessage) { return func(m *OutboundMessage) { m.APIVersion = v } }
	fields := func(v ...string) func(*OutboundMessage) { return func(m *OutboundMessage) { m.Fields = v } }
	for name, tc := range map[string]struct {
		change func(*OutboundMessage)
		want   []string
	}{
		"complete":            {func(*OutboundMessage) {}, nil},
		"no fields":           {fields(), nil},
		"field in other case": {fields("ID", "nAME"), nil},
		"invalid":             {func(m *OutboundMessage) { *m = OutboundMessage{Name: m.Name, Invalid: true} }, []string{incomplete}},
		"no label":            {func(m *OutboundMessage) { m.Label = "" }, []string{incomplete}},
		"no user":             {func(m *OutboundMessage) { m.User = "" }, []string{incomplete}},

		"no version":            {version(""), []string{incomplete}},
		"version without point": {version("65"), nil},
		"version 65.5":          {version("65.5"), []string{incomplete}},
		"version 65.":           {version("65."), []string{incomplete}},
		"version 65.00":         {version("65.00"), []string{incomplete}},
		"version 0":             {version("0"), nil},
		"version 7.0":           {version("7.0"), nil},
		"version v65":           {version("v65.0"), []string{incomplete}},
		"negative version":      {version("-65.0"), []string{incomplete}},

		"no endpoint":         {endpoint(""), []string{incomplete}},
		"relative":            {endpoint("/hook"), []string{incomplete}},
		"no scheme":           {endpoint("example.com/hook"), []string{incomplete}},
		"other scheme":        {endpoint("ftp://example.com/hook"), []string{incomplete}},
		"no host":             {endpoint("https:///hook"), []string{incomplete}},
		"only a port":         {endpoint("https://:443/hook"), []string{incomplete}},
		"opaque":              {endpoint("https:example.com"), []string{incomplete}},
		"malformed":           {endpoint("https://example.com/%zz"), []string{incomplete}},
		"user name":           {endpoint("https://me@example.com/hook"), []string{incomplete}},
		"user and password":   {endpoint("https://me:pw@example.com/hook"), []string{incomplete}},
		"empty user":          {endpoint("https://@example.com/hook"), []string{incomplete}},
		"fragment":            {endpoint("https://example.com/hook#part"), []string{incomplete}},
		"empty fragment":      {endpoint("https://example.com/hook#"), []string{incomplete}},
		"upper case scheme":   {endpoint("HTTPS://example.com/hook"), nil},
		"http":                {endpoint("http://example.com/hook"), nil},
		"http 79":             {endpoint("http://example.com:79/hook"), []string{incomplete}},
		"http 80":             {endpoint("http://example.com:80/hook"), nil},
		"http 443":            {endpoint("http://example.com:443/hook"), []string{incomplete}},
		"http 1023":           {endpoint("http://example.com:1023/hook"), []string{incomplete}},
		"http 1024":           {endpoint("http://example.com:1024/hook"), nil},
		"http 65535":          {endpoint("http://example.com:65535/hook"), nil},
		"http 65536":          {endpoint("http://example.com:65536/hook"), []string{incomplete}},
		"https 80":            {endpoint("https://example.com:80/hook"), []string{incomplete}},
		"https 443":           {endpoint("https://example.com:443/hook"), nil},
		"https 1023":          {endpoint("https://example.com:1023/hook"), []string{incomplete}},
		"https 1024":          {endpoint("https://example.com:1024/hook"), nil},
		"https 65535":         {endpoint("https://example.com:65535/hook"), nil},
		"https 65536":         {endpoint("https://example.com:65536/hook"), []string{incomplete}},
		"three endpoint ones": {endpoint("https://me@example.com:80/hook#part"), []string{incomplete, incomplete, incomplete}},

		"unknown field":         {fields("Name", "Gone__c"), []string{incomplete}},
		"unmodeled field":       {fields("Name", "LastActivityDate"), []string{unsupported}},
		"empty field":           {fields(""), []string{incomplete}},
		"repeated field":        {fields("Name", "NAME"), []string{incomplete}},
		"field three times":     {fields("Name", "NAME", "name"), []string{incomplete}},
		"repeated Id":           {fields("Id", "id"), []string{incomplete}},
		"address":               {fields("Site__c"), []string{unsupported}},
		"location":              {fields("place__c"), []string{unsupported}},
		"encrypted":             {fields("Secret__c"), []string{unsupported}},
		"base64":                {fields("Data__c"), []string{unsupported}},
		"stored only":           {fields("cipher__c"), []string{unsupported}},
		"stored formula":        {fields("Total__c"), []string{unsupported}},
		"stored elsewhere":      {fields("Other__c"), []string{incomplete}},
		"content of the object": {fields("body"), []string{unsupported}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := OutboundMessage{Name: "Order_Sent", Label: "Order sent", User: "sender@example.com", APIVersion: "65.0",
				Endpoint: "https://example.com/hook?token=hidden", Fields: []string{"Id", "Name"}}
			tc.change(&m)
			runs, problems := CheckOutbound(outboundSnapshot(), outboundObject(), m)
			var codes []string
			for _, p := range problems {
				codes = append(codes, p.Code)
				if p.Message == "" || m.Endpoint != "" && strings.Contains(p.Message, m.Endpoint) ||
					strings.Contains(p.Message, "example.com") || strings.Contains(p.Message, "hidden") {
					t.Errorf("message text %q", p.Message)
				}
			}
			if !slices.Equal(codes, tc.want) || runs != (len(tc.want) == 0) {
				t.Errorf("got %v %+v, want %v", runs, problems, tc.want)
			}
		})
	}
}

func TestCheckOutboundReportsAllInOrder(t *testing.T) {
	t.Parallel()
	m := OutboundMessage{Name: "Order_Sent", Fields: []string{"Site__c", "Gone__c", "Name", "name"}}
	runs, problems := CheckOutbound(outboundSnapshot(), outboundObject(), m)
	want := []struct{ code, text string }{
		{"outbound-incomplete", "name"}, {"outbound-incomplete", "user"}, {"outbound-incomplete", "endpoint"},
		{"outbound-incomplete", "API version"}, {"outbound-field-unsupported", "Site__c"},
		{"outbound-incomplete", "Gone__c"}, {"outbound-incomplete", `"name"`},
	}
	if runs || len(problems) != len(want) {
		t.Fatalf("got %v %+v", runs, problems)
	}
	for i, w := range want {
		if problems[i].Code != w.code || !strings.Contains(problems[i].Message, w.text) {
			t.Errorf("problem %d: got %+v, want %+v", i, problems[i], w)
		}
	}
}
