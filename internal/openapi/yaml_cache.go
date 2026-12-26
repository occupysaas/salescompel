package openapi

import (
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// scalarInfo is what the reader learns about one source scalar, once,
// however many copies of it aliases make.
type scalarInfo struct {
	kind Kind
	text string
	code Code
	// chars is the character count of text for a string or a number, else 0.
	chars int
	// keyID and keyChars describe the scalar's source text as a map key: equal
	// texts share an id, so checking a key for duplicates never hashes its
	// text again. keyID is 0 until the scalar is first used as a key.
	keyID    int
	keyChars int
}

// mapInfo is the checked key list of one source mapping, shared by every copy.
type mapInfo struct {
	// keys and chars are the keys accepted in document order and their
	// character counts.
	keys  []string
	chars []int
	// failCode refuses the key after the last accepted one, "" when none is
	// refused; the refusal's pointer is the map's own when failAtMap is set,
	// else that of failKey in the map.
	failCode  Code
	failAtMap bool
	failKey   string
}

// scalar resolves y once and returns the shared result.
func (r *yamlReader) scalar(y *yaml.Node) *scalarInfo {
	if s, ok := r.scalars[y]; ok {
		return s
	}
	kind, text, code := resolveScalar(y)
	r.resolved++
	s := &scalarInfo{kind: kind, text: text, code: code}
	if code == "" && (kind == KindString || kind == KindNumber) {
		s.chars = utf8.RuneCountInString(text)
	}
	r.scalars[y] = s
	return s
}

// mapKeys checks the keys of the source mapping y once and returns the
// shared result. A key must be a scalar, or an alias of one, with no tag
// outside the core schema, not the YAML 1.1 merge key, and not equal in text
// to an earlier key.
func (r *yamlReader) mapKeys(y *yaml.Node) *mapInfo {
	if m, ok := r.maps[y]; ok {
		return m
	}
	m := &mapInfo{}
	r.maps[y] = m
	if len(y.Content)%2 != 0 {
		m.failCode, m.failAtMap = CodeSyntax, true
		return m
	}
	seen := make(map[int]struct{})
	for i := 0; i < len(y.Content); i += 2 {
		k, ok := deref(y.Content[i])
		if !ok || k.Kind != yaml.ScalarNode {
			m.failCode, m.failAtMap = CodeSyntax, true
			return m
		}
		if k.Style == 0 && k.Value == "<<" {
			m.failCode, m.failKey = CodeYAMLTag, k.Value
			return m
		}
		s := r.scalar(k)
		if s.code == CodeYAMLTag {
			m.failCode, m.failKey = CodeYAMLTag, k.Value
			return m
		}
		r.keyIdentity(s, k)
		if _, dup := seen[s.keyID]; dup {
			m.failCode, m.failKey = CodeDuplicateKey, k.Value
			return m
		}
		seen[s.keyID] = struct{}{}
		m.keys = append(m.keys, k.Value)
		m.chars = append(m.chars, s.keyChars)
	}
	return m
}

// keyIdentity fills in the key id and character count of the scalar k once.
func (r *yamlReader) keyIdentity(s *scalarInfo, k *yaml.Node) {
	if s.keyID != 0 {
		return
	}
	id, ok := r.keyIDs[k.Value]
	if !ok {
		id = len(r.keyIDs) + 1
		r.keyIDs[k.Value] = id
	}
	r.hashed++
	s.keyID = id
	s.keyChars = utf8.RuneCountInString(k.Value)
}
