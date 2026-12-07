package mdapi

import (
	"slices"
	"strings"
	"testing"
)

func TestMergeKeepsRemainder(t *testing.T) {
	r := tree(t, "<CustomObject><label>old</label><description>d</description><inlineHelpText>h</inlineHelpText><fields><fullName>gone</fullName></fields><listViews><fullName>keep</fullName></listViews></CustomObject>")
	l := tree(t, "<CustomObject><label>new</label></CustomObject>")
	s := string(Merge(r, l, func(path []string) bool { return path[0] == "fields" }).Marshal())
	for _, v := range []string{"<label>new", "<description>d", "<inlineHelpText>h", "<fullName>keep"} {
		if !strings.Contains(s, v) {
			t.Fatal(s)
		}
	}
	if strings.Contains(s, "gone") {
		t.Fatal(s)
	}
}

func TestMergeOwnedFieldIdentity(t *testing.T) {
	r := tree(t, "<CustomObject><fields><fullName>Compat_P35_Gone__c</fullName></fields><fields><fullName>Name</fullName></fields></CustomObject>")
	l := tree(t, "<CustomObject/>")
	n := Merge(r, l, func(p []string) bool { return slices.Equal(p, []string{"fields", "Compat_P35_Gone__c"}) })
	if len(n.Children) != 1 || n.Children[0].Value("fullName") != "Name" {
		t.Fatal(string(n.Marshal()))
	}
}

func TestMergeLayoutItemsByPosition(t *testing.T) {
	r := tree(t, "<layoutColumns><layoutItems><field>Compat_P35_First</field><behavior>Edit</behavior></layoutItems></layoutColumns>")
	l := tree(t, "<layoutColumns><layoutItems><field>Compat_P35_New</field></layoutItems></layoutColumns>")
	n := Merge(r, l, nil)
	if len(n.Children) != 1 || n.Children[0].Value("field") != "Compat_P35_New" || n.Children[0].Value("behavior") != "Edit" {
		t.Fatal(string(n.Marshal()))
	}
}
