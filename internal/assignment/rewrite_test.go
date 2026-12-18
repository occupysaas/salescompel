package assignment

import (
	"bytes"
	"testing"
)

func sameSlice(a, b []byte) bool {
	return len(a) == len(b) && len(a) > 0 && &a[0] == &b[0]
}

func TestRewriteActive(t *testing.T) {
	file := leadFile(t)
	// Same states, names in another case: the very same bytes come back.
	if out := RewriteActive(file, map[string]bool{"INBOUND ROUTING": true, "fallback routing": false}); !sameSlice(out, file) {
		t.Fatalf("unchanged states rewrote the file:\n%s", out)
	}
	// true to false changes only that rule's <active> text.
	out := RewriteActive(file, map[string]bool{"Inbound Routing": false})
	want := bytes.Replace(file, []byte("<fullName>Inbound Routing</fullName>\n        <active>true</active>"),
		[]byte("<fullName>Inbound Routing</fullName>\n        <active>false</active>"), 1)
	if bytes.Equal(want, file) || !bytes.Equal(out, want) {
		t.Fatalf("true to false:\n%s", out)
	}
	// false to true, and the first rule off: two edits in one pass.
	out = RewriteActive(file, map[string]bool{"Fallback Routing": true})
	want = bytes.Replace(want, []byte("<fullName>Fallback Routing</fullName>\n        <active>false</active>"),
		[]byte("<fullName>Fallback Routing</fullName>\n        <active>true</active>"), 1)
	if !bytes.Equal(out, want) {
		t.Fatalf("swap:\n%s", out)
	}
	rules, err := Parse("Lead", out)
	if err != nil || rules[0].DeclaredActive || !rules[1].DeclaredActive {
		t.Fatal("the rewritten file:", rules, err)
	}

	// A file stored before Plan 76 may repeat <active>: each one is set, so a
	// client reading any of them sees the real state (D76-02).
	twice := []byte("<AssignmentRules" + metadataNamespace + "><assignmentRule><fullName>Twice</fullName>" +
		"<active>false</active><active>true</active><active/></assignmentRule></AssignmentRules>")
	wantTwice := "<AssignmentRules" + metadataNamespace + "><assignmentRule><fullName>Twice</fullName>" +
		"<active>false</active><active>false</active><active>false</active></assignmentRule></AssignmentRules>"
	if out := RewriteActive(twice, map[string]bool{}); string(out) != wantTwice {
		t.Fatalf("repeated <active>:\n%s", out)
	}

	// An absent <active> is inserted after </fullName> with its indentation
	// when the rule is active; comments and odd white space stay.
	absent := []byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- head -->\n<AssignmentRules" + metadataNamespace + ">\n" +
		"  <assignmentRule>\n\t\t<fullName>Third</fullName>  <!-- keep -->\n\t\t<ruleEntry><assignedTo>rep1@example.com</assignedTo></ruleEntry>\n" +
		"  </assignmentRule>\n  <assignmentRule><fullName>Fourth</fullName><active>1</active></assignmentRule>\n</AssignmentRules>\n<!-- tail -->\n")
	if out = RewriteActive(absent, map[string]bool{"third": false, "fourth": true}); !sameSlice(out, absent) {
		t.Fatalf("absent and inactive, or 1 for true, rewrote the file:\n%s", out)
	}
	out = RewriteActive(absent, map[string]bool{"Third": true})
	want = bytes.Replace(absent, []byte("<fullName>Third</fullName>"),
		[]byte("<fullName>Third</fullName>\n\t\t<active>true</active>"), 1)
	want = bytes.Replace(want, []byte("<active>1</active>"), []byte("<active>false</active>"), 1)
	if !bytes.Equal(out, want) {
		t.Fatalf("insert:\n%s\nwant:\n%s", out, want)
	}
	if rules, err = Parse("Lead", out); err != nil || !rules[0].DeclaredActive || rules[1].DeclaredActive {
		t.Fatal("the rewritten file:", rules, err)
	}

	// A self-closing <active/> and a prefixed namespace.
	prefixed := []byte(`<md:AssignmentRules xmlns:md="http://soap.sforce.com/2006/04/metadata">` +
		`<md:assignmentRule><md:fullName>A</md:fullName></md:assignmentRule>` +
		`<md:assignmentRule><md:active /><md:fullName>B</md:fullName></md:assignmentRule></md:AssignmentRules>`)
	out = RewriteActive(prefixed, map[string]bool{"a": true, "b": true})
	want = []byte(`<md:AssignmentRules xmlns:md="http://soap.sforce.com/2006/04/metadata">` +
		`<md:assignmentRule><md:fullName>A</md:fullName><md:active>true</md:active></md:assignmentRule>` +
		`<md:assignmentRule><md:active >true</md:active><md:fullName>B</md:fullName></md:assignmentRule></md:AssignmentRules>`)
	if !bytes.Equal(out, want) {
		t.Fatalf("prefixed:\n%s", out)
	}

	// A file that does not parse comes back as it is.
	broken := []byte(`<AssignmentRules><assignmentRule><fullName>A</fullName>`)
	if out = RewriteActive(broken, map[string]bool{"A": true}); !sameSlice(out, broken) {
		t.Fatalf("broken file: %s", out)
	}
}
