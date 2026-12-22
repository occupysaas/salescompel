package bounce

import (
	"strings"
	"testing"
)

const testKey = "0123456789ab"

func mustBase(t *testing.T, address string) Base {
	t.Helper()
	b, err := ParseBase(address)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTagLength(t *testing.T) {
	longest := strings.Repeat("b", 25)
	tag := mustBase(t, longest+"@example.com").Tag(testKey, newToken())
	if local, _, _ := strings.Cut(tag, "@"); len(local) != 64 {
		t.Fatalf("local part has %d octets", len(local))
	}
	mustBase(t, "b@"+strings.Repeat("d", 189))
	for i, bad := range []string{
		longest + "b@example.com", "bounces+x@example.com", "b@" + strings.Repeat("d", 190),
		"", "bounces", "@example.com", "bounces@", "Bounces <bounces@example.com>", "<bounces@example.com>", `"a b"@example.com`,
		"a..b@example.com", ".a@example.com", "bünces@example.com", "a@b@example.com", "a@[127.0.0.1]", "a@example.com\n", "a@example.com\r\nX: y",
	} {
		b, err := ParseBase(bad)
		if err == nil || b.Set() {
			t.Errorf("bad address %d accepted", i)
			continue
		}
		if bad != "" && strings.Contains(err.Error(), bad) {
			t.Errorf("the error for bad address %d holds it", i)
		}
	}
}

func TestTagRoundTrip(t *testing.T) {
	b, token := mustBase(t, "Bounces@Example.com"), newToken()
	tag := b.Tag(testKey, token)
	for i, a := range []string{tag, strings.ToUpper(tag), strings.ToLower(tag)} {
		if key, got, ok := b.Parse(a); !ok || key != testKey || got != token {
			t.Errorf("spelling %d: ok %v, key %v, token %v", i, ok, key == testKey, got == token)
		}
	}
	for name, a := range map[string]string{
		"short token": b.Tag(testKey, token[1:]), "long token": b.Tag(testKey, token+"a"),
		"spare bits":     b.Tag(testKey, token[:25]+"b"),
		"token alphabet": b.Tag(testKey, "1"+token[1:]), "key alphabet": b.Tag("g123456789ab", token),
		"domain": strings.Replace(tag, "Example.com", "example.org", 1), "subdomain": tag + ".org",
		"other name": "x" + tag, "no tag": "bounces@example.com", "no domain": strings.TrimSuffix(tag, "@Example.com"),
		"Kelvin sign": b.Tag(testKey, "\u212a"+token[1:]), "newline": tag + "\n", "empty": "",
	} {
		if _, _, ok := b.Parse(a); ok {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, ok := (Base{}).Parse("+" + testKey + token + "@"); ok {
		t.Error("the zero base accepted a tag")
	}
}
