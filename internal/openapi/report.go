package openapi

import "strconv"

// maxNotes is the most notes a conversion returns before its last note, which
// counts the rest.
const maxNotes = 1000

// location is a place in the source: the child of parent at token.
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

// recorder collects what one conversion reports about the source document:
// notes, warnings and blockers, each once per code and place, with the
// source pointer of that place. The converters embed it.
type recorder struct {
	notes    []Note
	more     int
	noted    map[noteKey]bool
	warnings []Note
	warned   map[noteKey]bool
	blockers []Blocker
	blocked  map[blockKey]bool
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
	r.notes = append(r.notes, Note{Code: code, Pointer: clippedPointer(parent, token), Text: noteTexts[code]})
}

// noteAt records the note code for the source node n.
func (r *recorder) noteAt(code string, n *Node) {
	r.note(code, n.parent, n.token)
}

// warn records the warning code for the child of parent at token, once. A
// warning is a note about something the converted document loses.
func (r *recorder) warn(code string, parent *Node, token string) {
	k := noteKey{code, location{parent, token}}
	if r.warned[k] {
		return
	}
	r.warned[k] = true
	r.warnings = append(r.warnings, Note{Code: code, Pointer: clippedPointer(parent, token), Text: noteTexts[code]})
}

// block records the blocker code for the child of parent at token, once.
func (r *recorder) block(code Code, parent *Node, token string) {
	k := blockKey{code, location{parent, token}}
	if r.blocked[k] {
		return
	}
	r.blocked[k] = true
	r.blockers = append(r.blockers, Blocker{Code: code, Pointer: clippedPointer(parent, token)})
}

// blockAt records the blocker code for the source node n.
func (r *recorder) blockAt(code Code, n *Node) {
	r.block(code, n.parent, n.token)
}

// finalNotes returns the notes, with the count of those left out.
func (r *recorder) finalNotes() []Note {
	if r.more == 0 {
		return r.notes
	}
	return append(r.notes, Note{Code: "notes-truncated", Text: strconv.Itoa(r.more) + " more notes"})
}
