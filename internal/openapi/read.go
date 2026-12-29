package openapi

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// Doc is a document that Read accepted.
type Doc struct {
	// Format is "json" or "yaml".
	Format string
	// Version is the version text as the document writes it, such as "3.0.3".
	Version string
	// Family is "2.0", "3.0" or "3.2".
	Family string
	// Root is the document's root map.
	Root *Node
}

// byteOrderMark is the UTF-8 encoding of U+FEFF.
var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

// Read reads an OpenAPI document under lim and checks its references.
//
// Invalid UTF-8 anywhere is CodeEncoding, before anything else. A leading
// UTF-8 byte order mark is skipped for parsing only; src is not changed. The
// document is JSON when its first byte after the mark and any JSON whitespace
// is "{", else YAML; a JSON document that fails to parse is CodeSyntax and is
// never read as YAML. The characters after the mark are counted against
// lim.JSONChars or lim.YAMLChars before parsing (CodeSize).
//
// The root must be a map holding exactly one of "swagger" and "openapi";
// otherwise it is CodeVersion at "". "swagger" must be "2.0" (a string, or a
// number written 2.0); "openapi" must be a string 3.0.<digits> or
// 3.2.<digits>; any other value is CodeVersion at its pointer. Then every
// reference is checked (checkRefs).
func Read(src []byte, lim Limits) (*Doc, error) {
	return read(src, lim, nil)
}

// read is Read, decoding YAML in the slot held, when it holds one (Slot).
func read(src []byte, lim Limits, held *Slot) (*Doc, error) {
	if !utf8.Valid(src) {
		return nil, &Error{Code: CodeEncoding}
	}
	body := bytes.TrimPrefix(src, byteOrderMark)
	format, limit := "yaml", lim.YAMLChars
	if isJSON(body) {
		format, limit = "json", lim.JSONChars
	}
	if utf8.RuneCount(body) > limit {
		return nil, &Error{Code: CodeSize}
	}
	var root *Node
	var err error
	if format == "json" {
		root, err = decodeJSON(body, lim)
	} else {
		root, err = decodeYAMLIn(body, lim, held)
	}
	if err != nil {
		return nil, err
	}
	version, family, err := findVersion(root)
	if err != nil {
		return nil, err
	}
	if err := checkRefs(root); err != nil {
		return nil, err
	}
	return &Doc{Format: format, Version: version, Family: family, Root: root}, nil
}

// isJSON reports whether the first byte of body after JSON whitespace is "{".
func isJSON(body []byte) bool {
	for _, c := range body {
		switch c {
		case ' ', '\t', '\r', '\n':
			continue
		case '{':
			return true
		}
		return false
	}
	return false
}

// findVersion returns the version text and family of a document's root.
func findVersion(root *Node) (version, family string, err error) {
	if root.Kind != KindMap {
		return "", "", &Error{Code: CodeVersion}
	}
	swagger, openapi := -1, -1
	for i, k := range root.Keys {
		switch k {
		case "swagger":
			swagger = i
		case "openapi":
			openapi = i
		}
	}
	switch {
	case (swagger < 0) == (openapi < 0):
		return "", "", &Error{Code: CodeVersion}
	case swagger >= 0:
		v := root.Values[swagger]
		if (v.Kind == KindString || v.Kind == KindNumber) && v.Text == "2.0" {
			return v.Text, "2.0", nil
		}
		return "", "", errorAt(CodeVersion, root, "swagger")
	}
	v := root.Values[openapi]
	if v.Kind == KindString {
		if family := openapiFamily(v.Text); family != "" {
			return v.Text, family, nil
		}
	}
	return "", "", errorAt(CodeVersion, root, "openapi")
}

// openapiFamily returns "3.0" for 3.0.<digits>, "3.2" for 3.2.<digits> and ""
// for anything else.
func openapiFamily(v string) string {
	for _, family := range []string{"3.0", "3.2"} {
		patch, ok := strings.CutPrefix(v, family+".")
		if ok && isDigits(patch, 10) {
			return family
		}
	}
	return ""
}
