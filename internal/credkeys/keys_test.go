package credkeys

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// k returns the standard base64 text of a 32-byte key filled with b.
func k(b byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, keySize))
}

// marker is a key whose text must never appear in an error.
var marker = k(0x4D)

func mustRing(t *testing.T, value string) *Ring {
	t.Helper()
	r, err := Parse(value, EnvKeys)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return r
}

// assertNoLeak fails when msg holds secret or its first eight characters.
func assertNoLeak(t *testing.T, msg, secret string) {
	t.Helper()
	if strings.Contains(msg, secret) || strings.Contains(msg, secret[:8]) {
		t.Fatalf("error %q holds key text", msg)
	}
}

func TestParseKeys(t *testing.T) {
	t.Parallel()
	urlSafe := base64.URLEncoding.EncodeToString(bytes.Repeat([]byte{0xFB}, keySize))
	unpadded := base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{0x4D}, keySize))
	short := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 31))
	long := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 33))
	aes128 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16))
	aes192 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 24))
	wrapped := marker[:20] + "\n" + marker[20:]
	// marker ends in "TU0="; "TU1=" sets padding bits that only Strict refuses.
	nonCanonical := strings.TrimSuffix(marker, "0=") + "1="
	x32 := strings.Repeat("x", 32)
	cases := []struct {
		name    string
		value   string
		wantIDs []string
		wantErr []string
		secret  string
	}{
		{name: "one", value: "a:" + k(1), wantIDs: []string{"a"}},
		{name: "several", value: "new:" + k(1) + ", old:" + k(2), wantIDs: []string{"new", "old"}},
		{name: "id chars", value: "k-1_X:" + k(1), wantIDs: []string{"k-1_X"}},
		{name: "id case-sensitive", value: "a:" + k(1) + ",A:" + k(2), wantIDs: []string{"a", "A"}},
		{name: "id of 32", value: x32 + ":" + k(1), wantIDs: []string{x32}},
		{name: "bad id chars", value: "bad.id:" + marker, wantErr: []string{"entry 1", "key id"}},
		{name: "id of 33", value: x32 + "x:" + marker, wantErr: []string{"entry 1: key id must be 1 to 32"}},
		{name: "empty id", value: ":" + marker, wantErr: []string{"entry 1: key id"}},
		{name: "duplicate", value: "a:" + marker + ",a:" + marker, wantErr: []string{"entry 2: duplicate key id"}},
		{name: "31 bytes", value: "a:" + short, wantErr: []string{"entry 1: key must decode to 32 bytes"}, secret: short},
		{name: "33 bytes", value: "a:" + long, wantErr: []string{"entry 1: key must decode to 32 bytes"}, secret: long},
		{name: "16 bytes", value: "a:" + aes128, wantErr: []string{"entry 1: key must decode to 32 bytes"}, secret: aes128},
		{name: "24 bytes", value: "a:" + aes192, wantErr: []string{"entry 1: key must decode to 32 bytes"}, secret: aes192},
		{name: "line break", value: "a:" + wrapped, wantErr: []string{"entry 1: key is not standard base64"}},
		{name: "url-safe", value: "a:" + urlSafe, wantErr: []string{"entry 1: key is not standard base64"}, secret: urlSafe},
		{name: "unpadded", value: "a:" + unpadded, wantErr: []string{"entry 1: key is not standard base64"}, secret: unpadded},
		{name: "non-canonical", value: "a:" + nonCanonical, wantErr: []string{"entry 1: key is not standard base64"}, secret: nonCanonical},
		{name: "empty middle", value: "a:" + marker + ",,b:" + marker, wantErr: []string{"entry 2: empty entry"}},
		{name: "trailing comma", value: "a:" + marker + ",", wantErr: []string{"entry 2: empty entry"}},
		{name: "no colon", value: "a" + marker, wantErr: []string{"entry 1: missing ':'"}},
		{name: "only key", value: marker, wantErr: []string{"entry 1: missing ':'"}},
		{name: "blank", value: "   ", wantErr: []string{"no keys"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, err := Parse(tc.value, EnvKeys)
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("Parse: %v", err)
				}
				if got := r.Primary(); got != tc.wantIDs[0] {
					t.Fatalf("Primary = %q, want %q", got, tc.wantIDs[0])
				}
				if got := r.IDs(); !reflect.DeepEqual(got, tc.wantIDs) {
					t.Fatalf("IDs = %q, want %q", got, tc.wantIDs)
				}
				return
			}
			if err == nil {
				t.Fatalf("Parse succeeded, want an error")
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, EnvKeys+": ") {
				t.Fatalf("error %q does not start with the variable", msg)
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(msg, want) {
					t.Fatalf("error %q does not hold %q", msg, want)
				}
			}
			secret := tc.secret
			if secret == "" {
				secret = marker
			}
			assertNoLeak(t, msg, secret)
		})
	}
}

func TestRingAccessorsAndFormat(t *testing.T) {
	t.Parallel()
	var nilRing *Ring
	if nilRing.Primary() != "" || nilRing.IDs() != nil {
		t.Fatalf("nil ring: Primary %q, IDs %v", nilRing.Primary(), nilRing.IDs())
	}
	r := mustRing(t, "a:"+marker+",b:"+k(2))
	ids := r.IDs()
	ids[0] = "changed"
	if r.Primary() != "a" {
		t.Fatalf("IDs returned the ring's own slice")
	}
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if got := fmt.Sprintf(format, r); got != "credkeys.Ring(2 keys)" {
			t.Fatalf("%s formats the ring as %q", format, got)
		}
	}
}

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := env[name]
		return v, ok
	}
}

func TestFromEnv(t *testing.T) {
	t.Parallel()
	const path = "/run/salescompel/keys"
	const bothSet = EnvKeys + " and " + EnvKeysFile + " are both set; set one"
	readOK := func(contents string) func(string) ([]byte, error) {
		return func(p string) ([]byte, error) {
			if p != path {
				return nil, errors.New("unexpected path")
			}
			return []byte(contents), nil
		}
	}
	readFail := func(string) ([]byte, error) {
		return nil, errors.New("open " + marker + ": permission denied")
	}
	cases := []struct {
		name      string
		env       map[string]string
		read      func(string) ([]byte, error)
		wantNil   bool
		wantID    string
		wantExact string
		wantStart string
	}{
		{name: "neither", env: map[string]string{}, read: readFail, wantNil: true},
		{name: "both blank", env: map[string]string{EnvKeys: "  ", EnvKeysFile: "\t"}, read: readFail, wantExact: bothSet},
		{name: "keys blank", env: map[string]string{EnvKeys: "  "}, read: readFail, wantExact: EnvKeys + ": no keys"},
		{name: "keys empty", env: map[string]string{EnvKeys: ""}, read: readFail, wantExact: EnvKeys + ": no keys"},
		{name: "both set", env: map[string]string{EnvKeys: "a:" + marker, EnvKeysFile: path}, read: readOK("a:" + marker), wantExact: bothSet},
		{name: "keys", env: map[string]string{EnvKeys: "a:" + marker}, read: readFail, wantID: "a"},
		{name: "keys, file blank", env: map[string]string{EnvKeys: "a:" + marker, EnvKeysFile: " "}, read: readFail, wantExact: bothSet},
		{name: "keys malformed", env: map[string]string{EnvKeys: "a" + marker}, read: readFail, wantStart: EnvKeys + ": entry 1"},
		{name: "file", env: map[string]string{EnvKeysFile: path}, read: readOK("a:" + marker + "\n"), wantID: "a"},
		{name: "file unreadable", env: map[string]string{EnvKeysFile: path}, read: readFail, wantExact: EnvKeysFile + ": cannot read the file"},
		{name: "file malformed", env: map[string]string{EnvKeysFile: path}, read: readOK("a" + marker), wantStart: EnvKeysFile + ": entry 1"},
		{name: "file empty", env: map[string]string{EnvKeysFile: path}, read: readOK(" \n"), wantExact: EnvKeysFile + ": no keys"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, err := fromLookup(lookupFrom(tc.env), tc.read)
			switch {
			case tc.wantNil:
				if r != nil || err != nil {
					t.Fatalf("got ring %v, error %v; want neither", r, err)
				}
			case tc.wantID != "":
				if err != nil {
					t.Fatalf("fromLookup: %v", err)
				}
				if r.Primary() != tc.wantID {
					t.Fatalf("Primary = %q, want %q", r.Primary(), tc.wantID)
				}
			default:
				if err == nil {
					t.Fatalf("fromLookup succeeded, want an error")
				}
				msg := err.Error()
				if tc.wantExact != "" && msg != tc.wantExact {
					t.Fatalf("error %q, want %q", msg, tc.wantExact)
				}
				if tc.wantStart != "" && !strings.HasPrefix(msg, tc.wantStart) {
					t.Fatalf("error %q does not start with %q", msg, tc.wantStart)
				}
				assertNoLeak(t, msg, marker)
			}
		})
	}
}
