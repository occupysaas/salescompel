package flow

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"salescompel/internal/extsvc"
	"salescompel/internal/metadata"
)

// Uses is what a compiled graph read from the catalog (D105-08): the
// External Service registrations its actions call, the objects it names with
// the flags the compiler and the run read and each field it uses, and the
// outbound messages its actions send. Graph.Fingerprint hashes it, so a run
// that calls out can tell whether the catalog it reloads after the callout
// still compiles the graph alike. Graph.Callouts is true when the graph has
// an External Service action.
type Uses struct {
	Services map[string]ServiceUse // by extsvc.FoldName of the name
	Objects  map[string]*ObjectUse // by lower-case object name
	Messages map[string]string     // <Object>.<Name> by its lower-case form
}

// ServiceUse is the version of a registration a graph was compiled against.
type ServiceUse struct {
	Name, ID string
	Revision int64
}

// ObjectUse is an object a graph names.
type ObjectUse struct {
	Name string

	// The object's flags the compiler and the run read.
	Createable, Updateable, Deletable, Queryable, HasActiveValidationRules, HasWorkflow bool

	// Fields holds the definition of each used field, by lower-case name.
	Fields map[string][]byte
}

// useService records a registration an action calls.
func (c *compiler) useService(s metadata.ExternalService) {
	if c.g.Uses.Services == nil {
		c.g.Uses.Services = map[string]ServiceUse{}
	}
	c.g.Uses.Services[extsvc.FoldName(s.Name)] = ServiceUse{Name: s.Name, ID: s.ID, Revision: s.Revision}
}

// use records the catalog object named object, matched ignoring case, and
// those of its fields named. Unknown names are left to the caller to
// report; without a catalog nothing is recorded.
func (c *compiler) use(object string, fields ...string) {
	if c.snap == nil || object == "" {
		return
	}
	o, err := c.snap.Object(object)
	if err != nil {
		return
	}
	key := strings.ToLower(o.Name)
	u := c.g.Uses.Objects[key]
	if u == nil {
		if c.g.Uses.Objects == nil {
			c.g.Uses.Objects = map[string]*ObjectUse{}
		}
		u = &ObjectUse{Name: o.Name, Createable: o.Createable, Updateable: o.Updateable, Deletable: o.Deletable,
			Queryable: o.Queryable, HasActiveValidationRules: o.HasActiveValidationRules, HasWorkflow: o.HasWorkflow}
		c.g.Uses.Objects[key] = u
	}
	for _, name := range fields {
		for _, f := range o.Fields {
			if strings.EqualFold(f.Name, name) {
				if u.Fields == nil {
					u.Fields = map[string][]byte{}
				}
				u.Fields[strings.ToLower(f.Name)] = fieldDefinition(f)
				break
			}
		}
	}
}

// fieldDefinition is the definition of f in the shape the catalog stores
// and metadata.DecodeDefinition reads (the field and its options), without
// the version key and also for kinds a definition can't be stored with.
func fieldDefinition(f metadata.Field) []byte {
	type definition struct {
		Field   metadata.Field   `json:"field"`
		Options metadata.Options `json:"options"`
	}
	b, err := json.Marshal(definition{f, f.Options})
	if err != nil {
		// A default value JSON can't hold: its text stands in for it.
		f.DefaultValue = fmt.Sprint(f.DefaultValue)
		b, err = json.Marshal(definition{f, f.Options})
	}
	if err != nil {
		return []byte("unencodable " + f.Name + " " + f.Type + " " + string(f.Options.Kind))
	}
	return b
}

// Fingerprint is a SHA-256 over g.Uses, encoded canonically: each part
// length-prefixed, maps sorted by key, counts before lists. The graph holds
// no flow version id, so the fingerprint covers none.
func (g *Graph) Fingerprint() [32]byte {
	h := sha256.New()
	put := func(parts ...string) {
		for _, p := range parts {
			h.Write(strconv.AppendInt(nil, int64(len(p)), 10))
			h.Write([]byte{':'})
			h.Write([]byte(p))
		}
	}
	put("services", strconv.Itoa(len(g.Uses.Services)))
	for _, k := range slices.Sorted(maps.Keys(g.Uses.Services)) {
		s := g.Uses.Services[k]
		put(k, s.Name, s.ID, strconv.FormatInt(s.Revision, 10))
	}
	put("objects", strconv.Itoa(len(g.Uses.Objects)))
	for _, k := range slices.Sorted(maps.Keys(g.Uses.Objects)) {
		o := g.Uses.Objects[k]
		flags := []bool{o.Createable, o.Updateable, o.Deletable, o.Queryable, o.HasActiveValidationRules, o.HasWorkflow}
		bits := make([]byte, len(flags))
		for i, on := range flags {
			bits[i] = '0'
			if on {
				bits[i] = '1'
			}
		}
		put(k, o.Name, string(bits), strconv.Itoa(len(o.Fields)))
		for _, f := range slices.Sorted(maps.Keys(o.Fields)) {
			put(f, string(o.Fields[f]))
		}
	}
	// Only a graph that sends a message has this part, so every other graph
	// keeps the fingerprint it had before there were messages.
	if len(g.Uses.Messages) > 0 {
		put("messages", strconv.Itoa(len(g.Uses.Messages)))
		for _, k := range slices.Sorted(maps.Keys(g.Uses.Messages)) {
			put(k, g.Uses.Messages[k])
		}
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}
