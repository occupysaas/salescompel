package credentials

import (
	"bytes"
	"errors"
	"net/url"
	"strings"
	"unicode"

	"salescompel/internal/mdapi"
)

// The conversion of rows stored before Plan 104 keeps a file it can't
// convert, and a retrieve zip stored before Plan 104 may hold a file with a
// secret. A secret is the value of an element or attribute named as
// secretName says, or the user name and password, the query or the fragment
// of a URL: checkURL refuses those, so a refused file may still hold one.

// BlankSecrets returns a copy of n in which every element and attribute
// whose name holds password, token or secret (as WithoutSecrets) is kept
// but empty, and every URL is without what may hold a secret (blankURL).
// The conversion keeps a refused file this way, so it mostly stays refused,
// by the same element or the same URL rule, without its secret; the
// conversion drops one that would not (an emptied secret element loses its
// child elements too). n is not changed.
func BlankSecrets(n *mdapi.Node) *mdapi.Node {
	if n == nil {
		return nil
	}
	out := &mdapi.Node{Name: n.Name, Text: blankURL(n.Text), Line: n.Line, Col: n.Col}
	for _, a := range n.Attr {
		if secretName(a.Name.Local) {
			a.Value = ""
		} else {
			a.Value = blankURL(a.Value)
		}
		out.Attr = append(out.Attr, a)
	}
	if secretName(n.Name) {
		out.Text = ""
		return out
	}
	for _, c := range n.Children {
		out.Children = append(out.Children, BlankSecrets(c))
	}
	return out
}

// Redacted returns a copy of n without the elements and attributes whose
// name holds password, token or secret (as WithoutSecrets) and with every
// URL without its user name and password, query and fragment, the "@", "?"
// and "#" included (stripURL). It is what leaves the server of credential
// bytes that were stored or sent as they are: a component stored before
// Plan 104, a remainder, a file a dry run keeps. For a file without mixed
// content (text beside child elements) its output, marshaled, is in the form
// HoldsSecret counts as holding no secret; one with mixed content may not
// marshal back byte for byte and counts as holding one, which fails closed.
// n is not changed.
func Redacted(n *mdapi.Node) *mdapi.Node {
	if n == nil {
		return nil
	}
	out := &mdapi.Node{Name: n.Name, Text: stripURL(n.Text), Line: n.Line, Col: n.Col}
	for _, a := range n.Attr {
		if !secretName(a.Name.Local) {
			a.Value = stripURL(a.Value)
			out.Attr = append(out.Attr, a)
		}
	}
	for _, c := range n.Children {
		if !secretName(c.Name) {
			out.Children = append(out.Children, Redacted(c))
		}
	}
	return out
}

// blankURL returns s without the secrets a URL may carry, when s, trimmed,
// holds "://". A user name or password becomes an empty one, a query an
// empty one and a fragment an empty one; the "@", "?" and "#" stay, so
// checkURL refuses the result for the same reason as s. The scheme, host
// and path stay. A text that doesn't parse as a URL becomes "". s is
// returned as it is when nothing changes.
func blankURL(s string) string { return redactURL(s, true) }

// stripURL is blankURL without the "@", "?" and "#": the result is "" or a
// text secretURL doesn't count (checkURL may still refuse its scheme). A
// rebuilt URL that is not one URL, or that secretURL counts, becomes "", so
// a second pass changes nothing.
func stripURL(s string) string {
	out := redactURL(s, false)
	if out == s {
		return s
	}
	if _, err := parseOneURL(out); err != nil || secretURL(out) {
		return ""
	}
	return out
}

func redactURL(s string, keepMarks bool) string {
	t := strings.TrimSpace(s)
	if !strings.Contains(t, "://") {
		return s
	}
	u, err := parseOneURL(t)
	if err != nil {
		return ""
	}
	hash := strings.Contains(t, "#")
	changed := false
	switch {
	case keepMarks && u.User != nil && u.User.String() != "":
		u.User = url.User("")
		changed = true
	case !keepMarks && u.User != nil:
		u.User = nil
		changed = true
	}
	switch {
	case keepMarks && u.RawQuery != "":
		u.RawQuery, u.ForceQuery = "", true
		changed = true
	case !keepMarks && (u.RawQuery != "" || u.ForceQuery):
		u.RawQuery, u.ForceQuery = "", false
		changed = true
	}
	if u.Fragment != "" || u.RawFragment != "" || !keepMarks && hash {
		u.Fragment, u.RawFragment = "", ""
		changed = true
	}
	if !changed {
		return s
	}
	out := u.String()
	if keepMarks && hash {
		out += "#"
	}
	return out
}

// secretURL reports a text that, trimmed, holds "://" and is a URL with a
// user name, a query or a fragment, or isn't one absolute URL (parseOneURL).
func secretURL(s string) bool {
	t := strings.TrimSpace(s)
	if !strings.Contains(t, "://") {
		return false
	}
	u, err := parseOneURL(t)
	return err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(t, "#")
}

func holdsSecretURL(n *mdapi.Node) bool {
	if secretURL(n.Text) {
		return true
	}
	for _, a := range n.Attr {
		if secretURL(a.Value) {
			return true
		}
	}
	for _, c := range n.Children {
		if holdsSecretURL(c) {
			return true
		}
	}
	return false
}

// HoldsSecret reports a credential file raw, parsed as n, that may hold a
// secret. It holds none only in the form a retrieve since Plan 104 writes,
// WithoutSecrets(n).Marshal() byte for byte, with no URL that holds a
// secret (secretURL); Redacted(n).Marshal() is in that form for a file
// without mixed content. Any other form counts as holding one: an XML
// comment, other formatting, mixed content or a secret element.
func HoldsSecret(raw []byte, n *mdapi.Node) bool {
	if n == nil || !bytes.Equal(raw, WithoutSecrets(n).Marshal()) {
		return true
	}
	return holdsSecretURL(n)
}

// errNotOneURL marks a text that holds "://" but is not one absolute URL.
var errNotOneURL = errors.New("not one absolute URL")

// parseOneURL parses t as one absolute URL. A text that url.Parse takes as
// a relative path, or with a second URL or a space in its path (where a
// user name and password would not be seen), fails, so the callers treat
// it as holding a secret.
func parseOneURL(t string) (*url.URL, error) {
	if strings.Count(t, "://") > 1 || strings.ContainsFunc(t, unicode.IsSpace) {
		return nil, errNotOneURL
	}
	u, err := url.Parse(t)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, errNotOneURL
	}
	return u, nil
}

// BlanksValues reports a node in which BlankSecrets changes a text or an
// attribute value outside the elements and attributes named as secrets: a
// URL it empties or shortens. A file the parser accepts would then convert
// with that value changed.
func BlanksValues(n *mdapi.Node) bool {
	if n == nil || secretName(n.Name) {
		return false
	}
	if blankURL(n.Text) != n.Text {
		return true
	}
	for _, a := range n.Attr {
		if !secretName(a.Name.Local) && blankURL(a.Value) != a.Value {
			return true
		}
	}
	for _, c := range n.Children {
		if BlanksValues(c) {
			return true
		}
	}
	return false
}
