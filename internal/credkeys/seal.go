package credkeys

import (
	"crypto/rand"
	"errors"
	"strings"
)

// Errors callers compare with errors.Is. None of them holds a secret.
var (
	ErrNoKey      = errors.New("no credential key is configured: set " + EnvKeys + " or " + EnvKeysFile)
	ErrUnknownKey = errors.New("credential secret was sealed with a key that is not configured")
	ErrOpen       = errors.New("credential secret cannot be opened")
	ErrOwner      = errors.New("invalid credential secret owner")
)

const (
	nonceSize = 12
	tagSize   = 16
	adPrefix  = "salescompel-credential-v1"
)

// OwnerKind names the kind of row that owns a secret (D104-04).
type OwnerKind string

// The owner kinds: a legacy named credential, or an external credential's
// principal.
const (
	OwnerNamedCredential OwnerKind = "nc"
	OwnerPrincipal       OwnerKind = "pr"
)

// Owner identifies the row and parameter a secret belongs to.
type Owner struct {
	Tenant string
	Kind   OwnerKind
	ID     string
	Name   string
}

// Sealed is a secret as stored: the key id, the nonce and the ciphertext with
// its tag.
type Sealed struct {
	KeyID      string
	Nonce      []byte
	Ciphertext []byte
}

// AdditionalData returns the bytes that bind a secret to its owner (D104-04).
func AdditionalData(o Owner) ([]byte, error) {
	if o.Tenant == "" || o.ID == "" || o.Name == "" {
		return nil, ErrOwner
	}
	if o.Kind != OwnerNamedCredential && o.Kind != OwnerPrincipal {
		return nil, ErrOwner
	}
	for _, f := range []string{o.Tenant, o.ID, o.Name} {
		if strings.ContainsRune(f, 0) {
			return nil, ErrOwner
		}
	}
	ad := adPrefix + "\x00" + o.Tenant + "\x00" + string(o.Kind) + "\x00" + o.ID + "\x00" + asciiLower(o.Name)
	return []byte(ad), nil
}

// asciiLower folds A-Z only, as the secret tables' unique indexes do with
// lower(name COLLATE "C"): two names those indexes keep apart never share
// additional data.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// Seal encrypts plaintext with the primary key under a fresh nonce.
func (r *Ring) Seal(o Owner, plaintext []byte) (Sealed, error) {
	if r == nil || len(r.keys) == 0 {
		return Sealed{}, ErrNoKey
	}
	ad, err := AdditionalData(o)
	if err != nil {
		return Sealed{}, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return Sealed{}, err
	}
	k := r.keys[0]
	return Sealed{KeyID: k.id, Nonce: nonce, Ciphertext: k.aead.Seal(nil, nonce, plaintext, ad)}, nil
}

// Open decrypts a sealed secret with the key it names.
func (r *Ring) Open(o Owner, s Sealed) ([]byte, error) {
	if r == nil || len(r.keys) == 0 {
		return nil, ErrNoKey
	}
	ad, err := AdditionalData(o)
	if err != nil {
		return nil, err
	}
	k, ok := r.find(s.KeyID)
	if !ok {
		return nil, ErrUnknownKey
	}
	if len(s.Nonce) != nonceSize || len(s.Ciphertext) < tagSize {
		return nil, ErrOpen
	}
	plaintext, err := k.aead.Open(nil, s.Nonce, s.Ciphertext, ad)
	if err != nil {
		return nil, ErrOpen
	}
	return plaintext, nil
}

func (r *Ring) find(id string) (key, bool) {
	for _, k := range r.keys {
		if k.id == id {
			return k, true
		}
	}
	return key{}, false
}
