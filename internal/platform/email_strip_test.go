package platform

import "testing"

func TestStripTagsDropsHiddenContent(t *testing.T) {
	for in, want := range map[string]string{
		"<html><head><title>T</title><style>p{color:red}</style></head><body><!-- note --><p>Hi &amp; bye</p><script>x()</script></body></html>": "Hi & bye",
		"<STYLE type=\"text/css\">a{}</STYLE >one<Script\n>y</SCRIPT>two":                                                                        "onetwo",
		"<styled>kept</styled><titles>kept too</titles>":                                                                                         "keptkept too",
		"a<!-- open comment":   "a",
		"b<style>never closed": "b",
		"İ<title>x</title>é":   "İé",
	} {
		if got := stripTags(in); got != want {
			t.Errorf("stripTags(%q) = %q, want %q", in, got, want)
		}
	}
}
