// Package credkeys holds the operator's credential keys and seals credential
// secrets with AES-256-GCM, bound to the secret's owner (Plan 104, Named and
// External Credentials).
//
// D104-05: the keys come from SALESCOMPEL_CREDENTIAL_KEYS, or from the file
// named by SALESCOMPEL_CREDENTIAL_KEYS_FILE, as a comma-separated list of
// "<id>:<base64>" entries. The first key seals; every key opens. Without
// either variable there is no ring, and every seal and open returns ErrNoKey.
//
// D104-04: the additional data binds the tenant, the owner kind and row id,
// and the parameter name with A-Z lower-cased (ASCII only, as the unique
// indexes on lower(name COLLATE "C")), so a ciphertext moved to another row
// fails to open.
//
// No error, panic or String output of this package holds key material, a
// plaintext or any part of a variable's value.
package credkeys

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

// The variables that hold the key list (D104-05). Set one, never both.
const (
	EnvKeys     = "SALESCOMPEL_CREDENTIAL_KEYS"
	EnvKeysFile = "SALESCOMPEL_CREDENTIAL_KEYS_FILE"
)

const (
	keySize     = 32
	maxKeyIDLen = 32
)

// Ring is the operator's list of keys. The first key seals; all keys open.
type Ring struct {
	keys []key
}

type key struct {
	id   string
	aead cipher.AEAD
}

// FromEnv reads the key list from the environment. It returns a nil ring and
// a nil error when neither variable is set.
func FromEnv() (*Ring, error) {
	return fromLookup(os.LookupEnv, os.ReadFile)
}

func fromLookup(lookup func(string) (string, bool), read func(string) ([]byte, error)) (*Ring, error) {
	keys, haveKeys := setValue(lookup, EnvKeys)
	path, haveFile := setValue(lookup, EnvKeysFile)
	switch {
	case haveKeys && haveFile:
		return nil, fmt.Errorf("%s and %s are both set; set one", EnvKeys, EnvKeysFile)
	case haveKeys:
		return Parse(keys, EnvKeys)
	case haveFile:
		contents, err := read(path)
		if err != nil {
			return nil, fmt.Errorf("%s: cannot read the file", EnvKeysFile)
		}
		return Parse(strings.TrimSpace(string(contents)), EnvKeysFile)
	default:
		return nil, nil
	}
}

// setValue reports a variable as set whenever it is present, also when it
// is blank: a blank key list stops start-up rather than meaning "no keys".
func setValue(lookup func(string) (string, bool), name string) (string, bool) {
	return lookup(name)
}

// Parse reads a key list. Errors name variable and the 1-based entry, never
// any part of value.
func Parse(value, variable string) (*Ring, error) {
	if strings.TrimSpace(value) == "" {
		return nil, fmt.Errorf("%s: no keys", variable)
	}
	entries := strings.Split(value, ",")
	ring := &Ring{keys: make([]key, 0, len(entries))}
	seen := make(map[string]bool, len(entries))
	for i, entry := range entries {
		n := i + 1
		k, reason := parseEntry(strings.TrimSpace(entry))
		if reason == "" && seen[k.id] {
			reason = "duplicate key id"
		}
		if reason != "" {
			return nil, fmt.Errorf("%s: entry %d: %s", variable, n, reason)
		}
		seen[k.id] = true
		ring.keys = append(ring.keys, k)
	}
	return ring, nil
}

// parseEntry returns the key, or a fixed reason that holds nothing of entry.
func parseEntry(entry string) (key, string) {
	if entry == "" {
		return key{}, "empty entry"
	}
	id, encoded, found := strings.Cut(entry, ":")
	if !found {
		return key{}, "missing ':' between key id and key"
	}
	if !validID(id) {
		return key{}, "key id must be 1 to 32 of A-Z a-z 0-9 _ -"
	}
	// The decoder skips line breaks even in strict mode; a key is one line.
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || strings.ContainsAny(encoded, "\r\n") {
		return key{}, "key is not standard base64"
	}
	if len(raw) != keySize {
		return key{}, "key must decode to 32 bytes"
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return key{}, "key cannot be used"
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return key{}, "key cannot be used"
	}
	return key{id: id, aead: aead}, ""
}

func validID(id string) bool {
	if len(id) == 0 || len(id) > maxKeyIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// Primary returns the id of the key that seals, or "" for a nil ring.
func (r *Ring) Primary() string {
	if r == nil || len(r.keys) == 0 {
		return ""
	}
	return r.keys[0].id
}

// IDs returns the key ids in list order, or nil for a nil ring.
func (r *Ring) IDs() []string {
	if r == nil {
		return nil
	}
	ids := make([]string, len(r.keys))
	for i, k := range r.keys {
		ids[i] = k.id
	}
	return ids
}

// String keeps the expanded keys out of formatted output.
func (r *Ring) String() string {
	if r == nil {
		return "credkeys.Ring(nil)"
	}
	return fmt.Sprintf("credkeys.Ring(%d keys)", len(r.keys))
}

// GoString keeps the expanded keys out of %#v output.
func (r *Ring) GoString() string {
	return r.String()
}
