package soql

import (
	"strings"

	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func (b *binder) resolvePath(obj metadata.Object, parts []string) ([]PathStep, metadata.Field, error) {
	if len(parts) == 0 {
		return nil, metadata.Field{}, malformed("malformed field path")
	}
	// spec: soql-06 — at most five relationship hops.
	if len(parts)-1 > maxPathLevels {
		return nil, metadata.Field{}, tooComplicated("relationship path is too deep")
	}
	cur := obj
	var path []PathStep
	for _, rel := range parts[:len(parts)-1] {
		target, via, err := b.resolveRel(cur, rel)
		if err != nil {
			return nil, metadata.Field{}, err
		}
		path = append(path, PathStep{Object: target, Via: via})
		cur = target
		b.joined[target.Name] = true
	}
	f, err := b.resolveField(cur, parts[len(parts)-1])
	if err != nil {
		return nil, metadata.Field{}, err
	}
	if len(b.joined) > maxJoinedObject {
		return nil, metadata.Field{}, tooComplicated("too many joined objects")
	}
	return path, f, nil
}

func (b *binder) resolveField(obj metadata.Object, name string) (metadata.Field, error) {
	if obj.Name == "Name" {
		for _, f := range obj.Fields {
			if strings.EqualFold(f.Name, name) {
				return f, nil
			}
		}
		return metadata.Field{}, contract.FieldProblem("INVALID_FIELD", "Field is unavailable", name)
	}
	// spec: soql-07
	f, err := b.snap.Field(obj.Name, name)
	if blob, ok := metadata.BlobQueryField(obj.Name); err != nil && ok && strings.EqualFold(blob.Name, name) {
		return blob, nil // Body and VersionData read as the URL that serves them
	}
	if err != nil {
		return metadata.Field{}, err
	}
	if !policy.Allowed(b.p, obj.Name, f) {
		return metadata.Field{}, contract.FieldProblem("INVALID_FIELD", "Field is unavailable", f.Name)
	}
	return f, nil
}

func (b *binder) resolveRel(obj metadata.Object, name string) (metadata.Object, metadata.Field, error) {
	for _, f := range obj.Fields {
		if f.RelationshipName == nil || !strings.EqualFold(*f.RelationshipName, name) {
			continue
		}
		if !policy.Allowed(b.p, obj.Name, f) {
			return metadata.Object{}, metadata.Field{}, contract.FieldProblem("INVALID_FIELD", "Field is unavailable", name)
		}
		if metadata.NameTraversable(obj.Name, f.Name) {
			return metadata.NameObject(f), f, nil
		}
		if len(f.ReferenceTo) == 0 {
			return metadata.Object{}, metadata.Field{}, contract.FieldProblem("INVALID_FIELD", "Field is unavailable", name)
		}
		target, err := b.object(f.ReferenceTo[0])
		if err != nil {
			return metadata.Object{}, metadata.Field{}, err
		}
		return target, f, nil
	}
	return metadata.Object{}, metadata.Field{}, contract.FieldProblem("INVALID_FIELD", "Field is unavailable", name)
}

// --- FIELDS() ---
