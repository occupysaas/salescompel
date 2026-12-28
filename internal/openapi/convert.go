package openapi

import "unicode/utf8"

// Options are the settings of one conversion.
type Options struct {
	// Limits bound the source; zero Limits mean DefaultLimits.
	Limits Limits
	// ServiceBinding maps a media type of the document to the media type it is
	// sent and read as: the compatibleMediaTypes of a registration's service
	// binding. Both sides compare by type and subtype, ignoring case and
	// parameters; a target other than application/json, text/plain or
	// application/x-www-form-urlencoded maps nothing.
	ServiceBinding map[string]string
	// Slot, when set and not released, is the caller's YAML decode slot:
	// the decode uses it and waits for no other (Slot).
	Slot *Slot
}

// Result is a document that Convert read and converted.
type Result struct {
	// SourceVersion and SourceFormat are the source's version text, such as
	// "3.0.3", and its format, "json" or "yaml".
	SourceVersion, SourceFormat string
	// Document is the converted document as canonical 3.2 JSON
	// (canonicalJSON), each place a blocker or warning refuses left out.
	Document []byte
	// Notes say what conversion changed; Warnings what the converted document
	// loses. Both are capped at 1000, each with a last entry that counts the
	// rest.
	Notes, Warnings []Note
	// Blockers are the places External Services cannot use, each once: those
	// of the version converters (Document false) and those of the common pass
	// (Document true).
	Blockers []Blocker
}

// Convert reads src under opt.Limits (Read), converts it to 3.2 by its
// version (convert2, convert3 or native), runs the common pass over the
// converted tree (commonPass) and writes the canonical document.
//
// A refusal of Read, or a converter over the node budget, is the *Error it
// returned, and nothing else is returned. So is a canonical document of more
// characters than lim.JSONChars (CodeSize): escapes, and the copies 2.0
// conversion makes, can make it larger than the source Read counted. Blockers do not stop conversion:
// the Result holds every blocker and a Document without the refused places.
// The source is read once.
func Convert(src []byte, opt Options) (*Result, error) {
	lim := opt.Limits
	if lim == (Limits{}) {
		lim = DefaultLimits()
	}
	doc, err := read(src, lim, opt.Slot)
	if err != nil {
		return nil, err
	}
	var (
		tree      *Node
		notes     []Note
		warnings  []Note
		blockers  []Blocker
		converted error
	)
	switch doc.Family {
	case "2.0":
		tree, notes, blockers, converted = convert2(doc, lim)
	case "3.0":
		tree, notes, warnings, blockers, converted = convert3(doc, lim)
	default:
		tree, notes, warnings, blockers, converted = native(doc, lim)
	}
	if converted != nil {
		return nil, converted
	}
	p := commonPass(tree, opt.ServiceBinding, warnings)
	document := canonicalJSON(tree, p.drop)
	if utf8.RuneCount(document) > lim.JSONChars {
		return nil, &Error{Code: CodeSize}
	}
	return &Result{
		SourceVersion: doc.Version,
		SourceFormat:  doc.Format,
		Document:      document,
		Notes:         notes,
		Warnings:      p.finalWarnings(),
		Blockers:      append(blockers, p.blockers...),
	}, nil
}
