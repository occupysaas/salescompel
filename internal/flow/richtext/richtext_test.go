package richtext

import (
	"reflect"
	"testing"
)

func TestRichText(t *testing.T) {
	txt := func(s string) Node { return Node{Text: s} }
	tag := func(s string, children ...Node) Node { return Node{Tag: s, Children: children} }
	for _, tc := range []struct {
		src  string
		want []Node
	}{
		{"<p><b>x</b><br/><i>y</i><u>z</u></p>", []Node{tag("p", tag("b", txt("x")), tag("br"), tag("i", txt("y")), tag("u", txt("z")))}},
		{"<ul><li>a</li></ul><ol><li>b</ol>", []Node{tag("ul", tag("li", txt("a"))), tag("ol", tag("li", txt("b")))}},
		{"<p><b>a</p>b", []Node{tag("p", tag("b", txt("a"))), txt("b")}},
		{"<b>unclosed", []Node{tag("b", txt("unclosed"))}},
		{"2 < 3 &amp; 4 &lt; 5", []Node{txt("2 < 3 & 4 < 5")}},
		{"<wrap><i onclick='bad()'>ok</i></wrap><script>gone</script><style>gone</style>", []Node{tag("i", txt("ok"))}},
		{"<a href='javascript:void(0)'>a</a><a href='data:text/plain,x'>b</a>", []Node{tag("a", txt("a")), tag("a", txt("b"))}},
	} {
		if got := Parse([]Segment{{Text: tc.src}}); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %#v want %#v", tc.src, got, tc.want)
		}
	}
	for _, href := range []string{"https://example.org", "http://example.org", "mailto:a@example.org"} {
		got := Parse([]Segment{{Text: "<a title='a>b' href='" + href + "'>"}, {Text: "</a>&amp;<b>", Literal: true}, {Text: "</a>"}})
		want := []Node{{Tag: "a", Href: href, Children: []Node{txt("</a>&amp;<b>")}}}
		if !reflect.DeepEqual(got, want) {
			t.Fatal(got)
		}
	}
}

func TestRichTextSlots(t *testing.T) {
	a := func(s string) Segment { return Segment{Text: s} }
	lit := func(s string) Segment { return Segment{Text: s, Literal: true} }
	link := func(href string) Node { return Node{Tag: "a", Href: href, Children: []Node{{Text: "x"}}} }
	for _, tc := range []struct {
		name  string
		parts []Segment
		want  Node
	}{
		{"path", []Segment{a(`<a href="https://example.org/`), lit("123"), a(`">x</a>`)}, link("https://example.org/123")},
		{"two attributes", []Segment{a(`<a title="`), lit(`"> ignored`), a(`" href="`), lit("mailto:x@y.org"), a(`">x</a>`)}, link("mailto:x@y.org")},
		{"scheme", []Segment{a("<a href="), lit("javascript:void(0)"), a(">x</a>")}, link("")},
		{"unquoted", []Segment{a("<a href=https://example.org/"), lit(`x " > y`), a(">x</a>")}, link(`https://example.org/x " > y`)},
		{"entities", []Segment{a("<a href='https://example.org/?a&amp;b=&#"), lit("65;&amp;"), a("'>x</a>")}, link("https://example.org/?a&b=&#65;&amp;")},
		{"ordinary characters", []Segment{a("<a href='https://example.org/\ue000"), lit("\ufffc"), a("'>x</a>")}, link("https://example.org/\ue000\ufffc")},
		{"outside", []Segment{lit("<"), a("b>")}, Node{Text: "<b>"}},
		{"script", []Segment{a("<script>"), lit("</script>"), a("gone</script>x")}, Node{Text: "x"}},
		{"aliases", []Segment{a("<strong><em>x</em>y</strong>")}, Node{Tag: "b", Children: []Node{{Tag: "i", Children: []Node{{Text: "x"}}}, {Text: "y"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Parse(tc.parts); !reflect.DeepEqual(got, []Node{tc.want}) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}
