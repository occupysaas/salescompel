package uiapi

import (
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// Describer is the caller's describe of an object: hidden fields are left
// out, and false means the object is hidden or unknown. The two cases look
// the same here by construction (D99-05).
type Describer func(object string) (records.Object, bool)

// Path is a checked field path in canonical names. The first segment of a
// requested name is always its object: "Contact.Account.Name" gives Object
// "Contact" and Hops ["Account", "Name"]; the last hop is the field.
type Path struct {
	Object string
	Hops   []string
}

// String gives the path in its dotted form.
func (p Path) String() string { return p.Object + "." + strings.Join(p.Hops, ".") }

// CheckPaths checks the requested names against the caller's describe of
// each object in objects (D99-11 to D99-13).
//
// A name applies to the object its first segment names. A name in req that
// is unknown or hidden at any hop fails its object: failed holds a fixed 400
// INVALID_FIELD for it and paths holds no entry. A name in optional that
// fails is dropped. err is set for a malformed name or too many hops in
// either list, for more names or objects than the limits allow, and for a
// req name whose object is not among objects; the
// maps are nil then. Within an object, req names come first, then optional
// ones, in request order and without duplicates.
func CheckPaths(objects []string, req, optional []string, d Describer) (map[string][]Path, map[string]error, error) {
	if len(req)+len(optional) > MaxFieldEntries || len(objects) > MaxRecordIDs {
		return nil, nil, tooMany()
	}
	for _, list := range [][]string{req, optional} {
		for _, name := range list {
			if _, err := nameSegments(name); err != nil {
				return nil, nil, err
			}
		}
	}
	var keys []string
	for _, o := range objects {
		if _, dup := matchKey(keys, o); !dup {
			keys = append(keys, o)
		}
	}
	// Each name is matched to its object once: the names of each object,
	// req before optional, in request order.
	type wanted struct {
		name     string
		required bool
	}
	byKey := map[string][]wanted{}
	for i, list := range [][]string{req, optional} {
		for _, name := range list {
			key, ok := matchKey(keys, rootOf(name))
			if !ok {
				if i == 0 {
					return nil, nil, invalidField()
				}
				continue
			}
			byKey[key] = append(byKey[key], wanted{name, i == 0})
		}
	}
	describe := cachedDescriber(d)
	paths, failed := map[string][]Path{}, map[string]error{}
	for _, key := range keys {
		var out []Path
		seen, ok := map[string]bool{}, true
		for _, w := range byKey[key] {
			p, found := walk(key, strings.Split(w.name, "."), describe)
			if !found {
				if w.required {
					ok = false
					break
				}
				continue
			}
			if s := p.String(); !seen[s] {
				seen[s] = true
				out = append(out, p)
			}
		}
		switch {
		case !ok:
			failed[key] = invalidField()
		case len(out) > 0:
			paths[key] = out
		}
	}
	return paths, failed, nil
}

// walk follows segs[1:] from the object key through the caller's describe,
// as the query binder resolves a relationship path: a hop is a field's
// relationship name; a name-traversable polymorphic hop leads to the
// generic name object, any other hop to the field's first target.
func walk(key string, segs []string, d Describer) (Path, bool) {
	cur, ok := d(key)
	if !ok {
		return Path{}, false
	}
	p := Path{Object: cur.Name, Hops: make([]string, 0, len(segs)-1)}
	for _, hop := range segs[1 : len(segs)-1] {
		f, found := relationship(cur, hop)
		if !found {
			return Path{}, false
		}
		switch {
		case metadata.NameTraversable(cur.Name, f.Name):
			cur = metadata.NameObject(f)
		case len(f.ReferenceTo) == 0:
			return Path{}, false
		default:
			next, visible := d(f.ReferenceTo[0])
			if !visible {
				return Path{}, false
			}
			cur = next
		}
		p.Hops = append(p.Hops, *f.RelationshipName)
	}
	last := segs[len(segs)-1]
	for _, f := range cur.Fields {
		if strings.EqualFold(f.Name, last) {
			p.Hops = append(p.Hops, f.Name)
			return p, true
		}
	}
	return Path{}, false
}

// relationship finds the field of o whose relationship name is hop.
func relationship(o records.Object, hop string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if f.RelationshipName != nil && strings.EqualFold(*f.RelationshipName, hop) {
			return f, true
		}
	}
	return metadata.Field{}, false
}

// matchKey returns the entry of keys that name matches case-insensitively.
func matchKey(keys []string, name string) (string, bool) {
	for _, k := range keys {
		if strings.EqualFold(k, name) {
			return k, true
		}
	}
	return "", false
}

// rootOf returns the first segment of a checked name.
func rootOf(name string) string {
	root, _, _ := strings.Cut(name, ".")
	return root
}

// cachedDescriber calls d at most once per object name within one check.
func cachedDescriber(d Describer) Describer {
	type entry struct {
		o  records.Object
		ok bool
	}
	cache := map[string]entry{}
	return func(object string) (records.Object, bool) {
		if e, hit := cache[object]; hit {
			return e.o, e.ok
		}
		o, ok := d(object)
		cache[object] = entry{o, ok}
		return o, ok
	}
}
