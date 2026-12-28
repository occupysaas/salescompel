package openapi

import (
	"strconv"
	"strings"
)

// maxNotes is the most notes, and separately the most warnings, a conversion
// returns before its last entry, which counts the rest.
const maxNotes = 1000

// The codes of the last note and the last warning that count the rest.
const (
	codeNotesTruncated    = "notes-truncated"
	codeWarningsTruncated = "warnings-truncated"
)

// moreWarningsText ends the text of the warnings-truncated entry.
const moreWarningsText = " more warnings"

// location is a place in a tree: the child of parent at token.
type location struct {
	parent *Node
	token  string
}

type noteKey struct {
	code string
	at   location
}

type blockKey struct {
	code Code
	at   location
}

// recorder collects what one pass reports about one tree: notes, warnings
// and blockers, each once per code and place, with the pointer of that place.
// The converters embed one for the source document; the common pass has one
// for the converted document, with document set, which marks what it reports.
type recorder struct {
	document     bool
	notes        []Note
	more         int
	noted        map[noteKey]bool
	warnings     []Note
	moreWarnings int
	warned       map[noteKey]bool
	blockers     []Blocker
	blocked      map[blockKey]bool
}

func newRecorder() recorder {
	return recorder{
		noted:   make(map[noteKey]bool),
		warned:  make(map[noteKey]bool),
		blocked: make(map[blockKey]bool),
	}
}

// note records the note code for the child of parent at token, once.
func (r *recorder) note(code string, parent *Node, token string) {
	k := noteKey{code, location{parent, token}}
	if r.noted[k] {
		return
	}
	r.noted[k] = true
	if len(r.notes) >= maxNotes {
		r.more++
		return
	}
	r.notes = append(r.notes, Note{Code: code, Pointer: clippedPointer(parent, token), Text: noteTexts[code], Document: r.document})
}

// noteAt records the note code for the node n.
func (r *recorder) noteAt(code string, n *Node) {
	r.note(code, n.parent, n.token)
}

// warn records the warning code for the child of parent at token, once. A
// warning is a note about something the converted document loses. Warnings
// are capped as notes are.
func (r *recorder) warn(code string, parent *Node, token string) {
	k := noteKey{code, location{parent, token}}
	if r.warned[k] {
		return
	}
	r.warned[k] = true
	r.addWarning(Note{Code: code, Pointer: clippedPointer(parent, token), Text: noteTexts[code], Document: r.document})
}

// warnAt records the warning code for the node n.
func (r *recorder) warnAt(code string, n *Node) {
	r.warn(code, n.parent, n.token)
}

// addWarning keeps w unless the cap is reached, and counts it then.
func (r *recorder) addWarning(w Note) {
	if len(r.warnings) >= maxNotes {
		r.moreWarnings++
		return
	}
	r.warnings = append(r.warnings, w)
}

// adoptWarnings adds list, the final warnings of another recorder, as they
// are, under this recorder's cap; the count of a truncation entry is added to
// the warnings left out.
func (r *recorder) adoptWarnings(list []Note) {
	for _, w := range list {
		if w.Code != codeWarningsTruncated {
			r.addWarning(w)
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSuffix(w.Text, moreWarningsText)); err == nil && n > 0 {
			r.moreWarnings += n
		}
	}
}

// block records the blocker code for the child of parent at token, once.
func (r *recorder) block(code Code, parent *Node, token string) {
	k := blockKey{code, location{parent, token}}
	if r.blocked[k] {
		return
	}
	r.blocked[k] = true
	r.blockers = append(r.blockers, Blocker{Code: code, Pointer: clippedPointer(parent, token), Document: r.document})
}

// blockAt records the blocker code for the node n.
func (r *recorder) blockAt(code Code, n *Node) {
	r.block(code, n.parent, n.token)
}

// finalNotes returns the notes, with the count of those left out.
func (r *recorder) finalNotes() []Note {
	if r.more == 0 {
		return r.notes
	}
	return append(r.notes, Note{Code: codeNotesTruncated, Text: strconv.Itoa(r.more) + " more notes"})
}

// finalWarnings returns the warnings, with the count of those left out in a
// last entry of code "warnings-truncated", pointer "" and text
// "<n> more warnings".
func (r *recorder) finalWarnings() []Note {
	if r.moreWarnings == 0 {
		return r.warnings
	}
	return append(r.warnings, Note{Code: codeWarningsTruncated, Text: strconv.Itoa(r.moreWarnings) + moreWarningsText})
}
