package load

import (
	"slices"
	"testing"
)

func TestObserveSeesCommittedObjects(t *testing.T) {
	a1 := sfID("00P000000000Ob1")
	var seen []string
	tt, l := filesRun(t, map[string]string{"Attachment.csv": "Id,ParentId,Name\n" + a1 + "," + fAcct + ",a.txt\n", "Attachments/" + a1: "bytes"},
		Options{Observe: func(phase, object string) { seen = append(seen, phase+" "+object) }})
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"records Account", "records Contact", "files Attachment"} {
		if !slices.Contains(seen, want) {
			t.Errorf("%q not in %q", want, seen)
		}
	}
}
