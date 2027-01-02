package outbound

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type node struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []node     `xml:",any"`
	Text     string     `xml:",chardata"`
}

func (n node) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name && a.Name.Space != "xmlns" {
			return a.Value
		}
	}
	return ""
}

// child returns the only child of that name.
func (n node) child(t *testing.T, name string) node {
	t.Helper()
	var found []node
	for _, c := range n.Children {
		if c.XMLName.Local == name {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s has %d elements %s, want one", n.XMLName.Local, len(found), name)
	}
	return found[0]
}

func parse(t *testing.T, doc []byte) node {
	t.Helper()
	var n node
	if err := xml.Unmarshal(doc, &n); err != nil {
		t.Fatalf("%v\n%s", err, doc)
	}
	return n
}

// description is a WSDL with everything it declares, by kind and full name.
type description struct {
	root     node
	prefixes map[string]string
	declared map[string]map[xml.Name]node
}

func describe(t *testing.T, doc []byte) description {
	t.Helper()
	d := description{root: parse(t, doc), prefixes: map[string]string{}, declared: map[string]map[xml.Name]node{}}
	for _, a := range d.root.Attrs {
		if a.Name.Space == "xmlns" {
			d.prefixes[a.Name.Local] = a.Value
		}
	}
	declare := func(kind, space string, n node) {
		name := xml.Name{Space: space, Local: n.attr("name")}
		if d.declared[kind] == nil {
			d.declared[kind] = map[xml.Name]node{}
		}
		if _, twice := d.declared[kind][name]; twice {
			t.Errorf("%s %v is declared twice", kind, name)
		}
		d.declared[kind][name] = n
	}
	for _, n := range d.root.Children {
		if n.XMLName.Local != "types" {
			declare(n.XMLName.Local, d.root.attr("targetNamespace"), n)
			continue
		}
		for _, schema := range n.Children {
			for _, s := range schema.Children {
				switch s.XMLName.Local {
				case "element":
					declare("element", schema.attr("targetNamespace"), s)
				case "complexType", "simpleType":
					declare("type", schema.attr("targetNamespace"), s)
				}
			}
		}
	}
	return d
}

func (d description) name(t *testing.T, ref string) xml.Name {
	t.Helper()
	prefix, local, ok := strings.Cut(ref, ":")
	if !ok || d.prefixes[prefix] == "" {
		t.Fatalf("the reference %q has no declared prefix", ref)
	}
	return xml.Name{Space: d.prefixes[prefix], Local: local}
}

// resolve finds what a reference names. The types of XML Schema have no node.
func (d description) resolve(t *testing.T, kind, ref string) node {
	t.Helper()
	name := d.name(t, ref)
	if kind == "type" && name.Space == schemaNS {
		if !slices.Contains([]string{"string", "boolean", "int", "double", "date", "dateTime"}, name.Local) {
			t.Errorf("unexpected schema type %s", ref)
		}
		return node{}
	}
	n, ok := d.declared[kind][name]
	if !ok {
		t.Errorf("the %s %s is not declared", kind, ref)
	}
	return n
}

// checkReferences follows every reference and returns their number.
func (d description) checkReferences(t *testing.T, n node) int {
	t.Helper()
	count := 0
	for _, a := range n.Attrs {
		kind := map[string]string{"type": "type", "base": "type", "element": "element", "message": "message", "binding": "binding"}[a.Name.Local]
		if n.XMLName.Local == "binding" && a.Name.Local == "type" {
			kind = "portType"
		}
		if kind != "" && a.Name.Space == "" {
			d.resolve(t, kind, a.Value)
			count++
		}
	}
	for _, c := range n.Children {
		count += d.checkReferences(t, c)
	}
	return count
}

// elements lists what a complex type declares, an extended type's first.
func (d description) elements(t *testing.T, typ node) []node {
	t.Helper()
	if typ.Children[0].XMLName.Local == "complexContent" {
		ext := typ.Children[0].child(t, "extension")
		return append(d.elements(t, d.resolve(t, "type", ext.attr("base"))), ext.child(t, "sequence").Children...)
	}
	return typ.child(t, "sequence").Children
}

// pattern is what a simple type allows: its own pattern in the WSDL, or for a
// type of XML Schema the part of it that is written here.
func (d description) pattern(t *testing.T, typ node, ref string) string {
	t.Helper()
	if typ.XMLName.Local == "simpleType" {
		return typ.child(t, "restriction").child(t, "pattern").attr("value")
	}
	return map[string]string{
		"string": `(?s).*`, "boolean": `true|false|1|0`, "int": `-?[0-9]+`, "double": `-?[0-9]+(\.[0-9]+)?`,
		"date": `\d{4}-\d\d-\d\d`, "dateTime": `\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z`,
	}[d.name(t, ref).Local]
}

// check compares an element with its declaration, with all it holds. It
// returns every difference.
func (d description) check(t *testing.T, space string, decl, got node) []string {
	t.Helper()
	path := decl.attr("name")
	if got.XMLName != (xml.Name{Space: space, Local: path}) {
		return []string{fmt.Sprintf("got the element %v, want %s", got.XMLName, path)}
	}
	if got.attr("nil") == "true" {
		if decl.attr("nillable") != "true" || got.Text != "" {
			return []string{path + " may not be nil"}
		}
		return nil
	}
	var typ node
	inner := space
	if ref := decl.attr("type"); ref == "" {
		typ = decl.child(t, "complexType")
	} else {
		typ, inner = d.resolve(t, "type", ref), d.name(t, ref).Space
		if is := got.attr("type"); is != "" && is != "sf:"+d.name(t, ref).Local {
			return []string{path + " has the type " + is}
		}
	}
	if typ.XMLName.Local != "complexType" {
		if len(got.Children) > 0 {
			return []string{path + " holds elements"}
		}
		if pattern := d.pattern(t, typ, decl.attr("type")); !regexp.MustCompile(`^(?:` + pattern + `)$`).MatchString(got.Text) {
			return []string{path + " has a value of another type"}
		}
		return nil
	}
	var out []string
	rest := got.Children
	for _, e := range d.elements(t, typ) {
		low, high := 1, 1
		if e.attr("minOccurs") == "0" {
			low = 0
		}
		if m := e.attr("maxOccurs"); m != "" {
			high, _ = strconv.Atoi(m)
		}
		n := 0
		// Every element's namespace is that of its declaring schema: here an
		// extended type and its base share one.
		for ; len(rest) > 0 && rest[0].XMLName.Local == e.attr("name"); n++ {
			out = append(out, d.check(t, inner, e, rest[0])...)
			rest = rest[1:]
		}
		if n < low || n > high {
			out = append(out, fmt.Sprintf("%s has %d elements %s, want %d to %d", path, n, e.attr("name"), low, high))
		}
	}
	for _, r := range rest {
		out = append(out, path+" holds an undeclared or misplaced "+r.XMLName.Local)
	}
	return out
}

var allTypes = []Column{{"Name", "string"}, {"OwnerId", "ID"}, {"AnnualRevenue", "double"}, {"Size__c", "int"},
	{"Active__c", "boolean"}, {"Since__c", "date"}, {"LastModifiedDate", "dateTime"}}

func TestWSDL(t *testing.T) {
	t.Parallel()
	const endpoint = `https://example.com/hook?a=1&b="2"<`
	doc, err := WSDL("Account", allTypes, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	d := describe(t, doc)
	// The fields, and 18 more references that are the same in each WSDL.
	if n := d.checkReferences(t, d.root); n != len(allTypes)+18 {
		t.Errorf("got %d references", n)
	}
	service := d.root.child(t, "service")
	port := service.child(t, "port")
	if got := port.child(t, "address").attr("location"); got != endpoint {
		t.Errorf("got the address %q", got)
	}
	binding := d.root.child(t, "binding")
	if got := []string{service.attr("name"), port.attr("name"), binding.attr("name"), d.root.child(t, "portType").attr("name")}; !slices.Equal(got,
		[]string{"NotificationService", "Notification", "NotificationBinding", "NotificationPort"}) {
		t.Errorf("got the names %v", got)
	}
	if b := binding.child(t, "binding"); b.attr("style") != "document" || b.attr("transport") != httpNS {
		t.Errorf("got the binding %v", b.Attrs)
	}
	if _, err := WSDL(`A"b`, nil, endpoint); err == nil {
		t.Error("accepted an object name that XML does not allow")
	}
	if _, err := WSDL("Account", []Column{{"a><b", "string"}}, endpoint); err == nil {
		t.Error("accepted a field name that XML does not allow")
	}
	for _, typ := range []string{"", "base64Binary", `string" minOccurs="1`} {
		if _, err := WSDL("Account", []Column{{"Name", typ}}, endpoint); err == nil {
			t.Errorf("accepted the type %q", typ)
		}
	}
}

// What is sent and what is read must be what the WSDL says.
func TestEnvelopeMatchesWSDL(t *testing.T) {
	t.Parallel()
	doc, err := WSDL("Account", allTypes, "https://example.com/hook")
	if err != nil {
		t.Fatal(err)
	}
	d := describe(t, doc)
	values := map[string]any{"Name": "A", "OwnerId": "005000000000001AAA", "AnnualRevenue": "1.5", "Size__c": "2",
		"Active__c": false, "Since__c": "2026-01-02", "LastModifiedDate": "2026-01-02T03:04:05.000+0000"}
	sent, _, err := Envelope(header(allTypes...), []Notification{
		{ID: "04l000000000001AAA", RecordID: "001000000000001AAA", Values: values},
		{ID: "04l000000000002AAA", RecordID: "001000000000002AAA", Values: map[string]any{"Since__c": "2026-01-02"}},
		{ID: "04l000000000003AAA", RecordID: "001000000000003AAA"},
	})
	if err != nil {
		t.Fatal(err)
	}
	notifications := d.declared["element"][xml.Name{Space: outboundNS, Local: "notifications"}]
	body := parse(t, sent).child(t, "Body")
	if diff := d.check(t, outboundNS, notifications, body.child(t, "notifications")); diff != nil {
		t.Errorf("the envelope differs from the WSDL: %v", diff)
	}
	full := body.Children[0].Children[5].child(t, "sObject")
	if len(full.Children) != len(allTypes)+1 {
		t.Errorf("a full record holds %d elements", len(full.Children))
	}
	response := d.declared["element"][xml.Name{Space: outboundNS, Local: "notificationsResponse"}]
	if diff := d.check(t, outboundNS, response, parse(t, []byte(ackTrue)).child(t, "Body").Children[0]); diff != nil {
		t.Errorf("the acknowledgment differs from the WSDL: %v", diff)
	}

	// The comparison itself finds a difference.
	for name, change := range map[string][2]string{
		"order":     {"<sf:Name>A</sf:Name><sf:OwnerId>005000000000001AAA</sf:OwnerId>", "<sf:OwnerId>005000000000001AAA</sf:OwnerId><sf:Name>A</sf:Name>"},
		"extra":     {"<sf:Name>A</sf:Name>", "<sf:Name>A</sf:Name><sf:Phone>1</sf:Phone>"},
		"namespace": {"<sf:Name>A</sf:Name>", "<Name>A</Name>"},
		"missing":   {"<sf:Id>001000000000001AAA</sf:Id>", ""},
		"type":      {`xsi:type="sf:Account"`, `xsi:type="sf:Contact"`},
		"id":        {"<sf:Id>001000000000001AAA</sf:Id>", "<sf:Id>001000000000001</sf:Id>"},
		"number":    {"<sf:Size__c>2</sf:Size__c>", "<sf:Size__c>2.0</sf:Size__c>"},
		"date":      {"<sf:Since__c>2026-01-02</sf:Since__c>", "<sf:Since__c>2026-01-02T00:00:00Z</sf:Since__c>"},
	} {
		changed := strings.Replace(string(sent), change[0], change[1], 1)
		if changed == string(sent) {
			t.Fatalf("%s: nothing changed", name)
		}
		if d.check(t, outboundNS, notifications, parse(t, []byte(changed)).child(t, "Body").Children[0]) == nil {
			t.Errorf("%s: no difference found", name)
		}
	}
}
