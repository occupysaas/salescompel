package mdapi

import (
	"reflect"
	"slices"
	"testing"
)

func TestContentPairs(t *testing.T) {
	files := map[string][]byte{
		"classes/A.cls":                   nil,
		"classes/A.cls-meta.xml":          nil,
		"classes/Lone.cls":                nil,
		"classes/Orphan.cls-meta.xml":     nil,
		"email/F/T.email":                 nil,
		"email/F/T.email-meta.xml":        nil,
		"email/F-meta.xml":                nil,
		"objects/Account.object":          nil,
		"objects/Account.object-meta.xml": nil,
		"package.xml":                     nil,
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	dirs := map[string]string{"classes": "ApexClass", "email": "EmailTemplate"}

	pairs, used := ContentPairs(names, files, dirs)
	want := []ContentPair{
		{Dir: "classes", FullName: "A", Content: "classes/A.cls", Meta: "classes/A.cls-meta.xml"},
		{Dir: "email", FullName: "F/T", Content: "email/F/T.email", Meta: "email/F/T.email-meta.xml"},
	}
	if !reflect.DeepEqual(pairs, want) {
		t.Fatalf("pairs = %+v, want %+v", pairs, want)
	}
	wantUsed := map[string]bool{
		"classes/A.cls": true, "classes/A.cls-meta.xml": true,
		"email/F/T.email": true, "email/F/T.email-meta.xml": true,
	}
	if !reflect.DeepEqual(used, wantUsed) {
		t.Fatalf("used = %v, want %v", used, wantUsed)
	}

	// A narrower dirs map pairs only its own folders.
	pairs, _ = ContentPairs(names, files, map[string]string{"email": "EmailTemplate"})
	if len(pairs) != 1 || pairs[0].FullName != "F/T" {
		t.Fatalf("email only: %+v", pairs)
	}
	// The order of names is kept.
	slices.Reverse(names)
	pairs, _ = ContentPairs(names, files, dirs)
	if len(pairs) != 2 || pairs[0].Dir != "email" || pairs[1].Dir != "classes" {
		t.Fatalf("reversed order: %+v", pairs)
	}
}
