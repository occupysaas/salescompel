package bounce

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func FuzzParseReport(f *testing.F) {
	files, err := filepath.Glob("testdata/*.eml")
	if err != nil || len(files) == 0 {
		f.Fatal(files, err)
	}
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
		f.Add(bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n")))
	}
	base, err := ParseBase("bounces@example.com")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, message []byte) {
		r, err := ParseReport(bytes.NewReader(message), base)
		for what, text := range map[string]string{"reason": r.Reason, "recipient": r.Recipient} {
			if n := utf8.RuneCountInString(text); n > maxText || !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl) {
				t.Errorf("%s of %d characters: %q", what, n, text)
			}
		}
		if r.Kind == None && r.Recipient+r.Reason != "" || err != nil && r.Kind != None || r.Kind != None && r.Token == "" {
			t.Errorf("kind %d, reason %q, token %v, %v", r.Kind, r.Reason, r.Token != "", err)
		}
	})
}
