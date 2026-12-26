package credkeys

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

var testOwner = Owner{Tenant: "t1", Kind: OwnerPrincipal, ID: "0pq000000000001AAA", Name: "Password"}

func mustSeal(t *testing.T, r *Ring, o Owner, plaintext string) Sealed {
	t.Helper()
	s, err := r.Seal(o, []byte(plaintext))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	return s
}

func TestSealRoundTrip(t *testing.T) {
	t.Parallel()
	r := mustRing(t, "a:"+k(1))
	s := mustSeal(t, r, testOwner, "s3cret")
	if s.KeyID != "a" || len(s.Nonce) != 12 || len(s.Ciphertext) != 6+16 {
		t.Fatalf("sealed: key %q, nonce %d bytes, ciphertext %d bytes", s.KeyID, len(s.Nonce), len(s.Ciphertext))
	}
	if bytes.Contains(s.Ciphertext, []byte("s3cret")) {
		t.Fatalf("ciphertext holds the plaintext")
	}
	got, err := r.Open(testOwner, s)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if string(got) != "s3cret" {
		t.Fatalf("Open = %q", got)
	}
}

func TestFreshNonce(t *testing.T) {
	t.Parallel()
	r := mustRing(t, "a:"+k(1))
	s1 := mustSeal(t, r, testOwner, "same")
	s2 := mustSeal(t, r, testOwner, "same")
	if bytes.Equal(s1.Nonce, s2.Nonce) {
		t.Fatalf("two seals used one nonce")
	}
	if bytes.Equal(s1.Ciphertext, s2.Ciphertext) {
		t.Fatalf("two seals gave one ciphertext")
	}
}

func TestWrongKeyFails(t *testing.T) {
	t.Parallel()
	s := mustSeal(t, mustRing(t, "a:"+k(1)), testOwner, "s3cret")
	if _, err := mustRing(t, "a:"+k(2)).Open(testOwner, s); !errors.Is(err, ErrOpen) {
		t.Fatalf("other key bytes: err %v, want ErrOpen", err)
	}
	if _, err := mustRing(t, "b:"+k(1)).Open(testOwner, s); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("other key id: err %v, want ErrUnknownKey", err)
	}
}

func TestOpenOldKey(t *testing.T) {
	t.Parallel()
	s := mustSeal(t, mustRing(t, "old:"+k(2)), testOwner, "s3cret")
	both := mustRing(t, "new:"+k(1)+",old:"+k(2))
	got, err := both.Open(testOwner, s)
	if err != nil || string(got) != "s3cret" {
		t.Fatalf("Open with the second key = %q, %v", got, err)
	}
	if fresh := mustSeal(t, both, testOwner, "s3cret"); fresh.KeyID != "new" {
		t.Fatalf("sealed with %q, want the first key", fresh.KeyID)
	}
}

func TestSealBindsOwner(t *testing.T) {
	t.Parallel()
	r := mustRing(t, "a:"+k(1))
	s := mustSeal(t, r, testOwner, "s3cret")
	moved := map[string]func(o *Owner){
		"tenant":     func(o *Owner) { o.Tenant = "t2" },
		"kind":       func(o *Owner) { o.Kind = OwnerNamedCredential },
		"recreated":  func(o *Owner) { o.ID = "0pq000000000002AAA" },
		"other name": func(o *Owner) { o.Name = "Username" },
	}
	for name, change := range moved {
		o := testOwner
		change(&o)
		if _, err := r.Open(o, s); !errors.Is(err, ErrOpen) {
			t.Fatalf("%s: err %v, want ErrOpen", name, err)
		}
	}
	upper := testOwner
	upper.Name = "PASSWORD"
	if got, err := r.Open(upper, s); err != nil || string(got) != "s3cret" {
		t.Fatalf("name in other case: %q, %v", got, err)
	}
	// Names the ASCII-only unique indexes keep apart: the Kelvin sign folds to
	// "k" in Unicode, yet may not open a "Key" secret.
	keyed := mustSeal(t, r, Owner{Tenant: "t1", Kind: OwnerPrincipal, ID: testOwner.ID, Name: "Key"}, "v")
	for _, name := range []string{"\u212Aey", "\u212AEY"} {
		if _, err := r.Open(Owner{Tenant: "t1", Kind: OwnerPrincipal, ID: testOwner.ID, Name: name}, keyed); !errors.Is(err, ErrOpen) {
			t.Fatalf("name %q: err %v, want ErrOpen", name, err)
		}
	}
	flipped := s
	flipped.Ciphertext = bytes.Clone(s.Ciphertext)
	flipped.Ciphertext[0] ^= 1
	if _, err := r.Open(testOwner, flipped); !errors.Is(err, ErrOpen) {
		t.Fatalf("flipped byte: err %v, want ErrOpen", err)
	}
	shortNonce := s
	shortNonce.Nonce = s.Nonce[:11]
	if _, err := r.Open(testOwner, shortNonce); !errors.Is(err, ErrOpen) {
		t.Fatalf("11-byte nonce: err %v, want ErrOpen", err)
	}
	shortText := s
	shortText.Ciphertext = s.Ciphertext[:15]
	if _, err := r.Open(testOwner, shortText); !errors.Is(err, ErrOpen) {
		t.Fatalf("15-byte ciphertext: err %v, want ErrOpen", err)
	}
}

func TestAdditionalData(t *testing.T) {
	t.Parallel()
	ad, err := AdditionalData(testOwner)
	if err != nil {
		t.Fatalf("AdditionalData: %v", err)
	}
	want := "salescompel-credential-v1\x00t1\x00pr\x000pq000000000001AAA\x00password"
	if string(ad) != want {
		t.Fatalf("AdditionalData = %q, want %q", ad, want)
	}
	r := mustRing(t, "a:"+k(1))
	s := mustSeal(t, r, testOwner, "s3cret")
	bad := map[string]func(o *Owner){
		"empty tenant": func(o *Owner) { o.Tenant = "" },
		"empty id":     func(o *Owner) { o.ID = "" },
		"empty name":   func(o *Owner) { o.Name = "" },
		"empty kind":   func(o *Owner) { o.Kind = "" },
		"other kind":   func(o *Owner) { o.Kind = "xx" },
		"nul tenant":   func(o *Owner) { o.Tenant = "t\x001" },
		"nul kind":     func(o *Owner) { o.Kind = "pr\x00" },
		"nul id":       func(o *Owner) { o.ID = "0pq\x00" },
		"nul name":     func(o *Owner) { o.Name = "Pass\x00word" },
	}
	for name, change := range bad {
		o := testOwner
		change(&o)
		if _, err := AdditionalData(o); !errors.Is(err, ErrOwner) {
			t.Fatalf("%s: AdditionalData err %v, want ErrOwner", name, err)
		}
		if _, err := r.Seal(o, []byte("s3cret")); !errors.Is(err, ErrOwner) {
			t.Fatalf("%s: Seal err %v, want ErrOwner", name, err)
		}
		if _, err := r.Open(o, s); !errors.Is(err, ErrOwner) {
			t.Fatalf("%s: Open err %v, want ErrOwner", name, err)
		}
	}
}

func TestNoKey(t *testing.T) {
	t.Parallel()
	sealed := mustSeal(t, mustRing(t, "a:"+k(1)), testOwner, "s3cret")
	for name, r := range map[string]*Ring{"nil": nil, "empty": {}} {
		if _, err := r.Seal(testOwner, []byte("s3cret")); !errors.Is(err, ErrNoKey) {
			t.Fatalf("%s ring: Seal err %v, want ErrNoKey", name, err)
		}
		if _, err := r.Seal(Owner{}, []byte("s3cret")); !errors.Is(err, ErrNoKey) {
			t.Fatalf("%s ring, bad owner: Seal err %v, want ErrNoKey", name, err)
		}
		if _, err := r.Open(testOwner, sealed); !errors.Is(err, ErrNoKey) {
			t.Fatalf("%s ring: Open err %v, want ErrNoKey", name, err)
		}
	}
	msg := ErrNoKey.Error()
	if !strings.Contains(msg, EnvKeys) || !strings.Contains(msg, EnvKeysFile) {
		t.Fatalf("ErrNoKey %q does not name both variables", msg)
	}
}
