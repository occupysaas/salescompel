package dryrun

import (
	"errors"
	"fmt"

	"salescompel/internal/extsvc"
	"salescompel/internal/metadeploy"
	"salescompel/internal/openapi"
)

// The dry run of an External Service registration (Plan 105, D105-05)
// converts its schema as the deploy does: a registration that converts is
// supported and reports its source version and its count of active
// operations; one that can't is reported once per blocker, by code and JSON
// pointer. No item quotes a value of the document.

// serviceFacts is what the dry run reads of a registration file.
type serviceFacts struct {
	version  string
	active   int
	blockers []openapi.Blocker
}

// readService converts and models md's schema. A refusal of the reader (an
// openapi.Error) counts as one blocker. ok is false when the schema fails
// for another reason, which the deploy's own message reports.
func readService(md *extsvc.Metadata) (f serviceFacts, ok bool) {
	res, err := openapi.Convert(md.Schema, openapi.Options{ServiceBinding: md.Binding})
	if err != nil {
		var oe *openapi.Error
		if !errors.As(err, &oe) {
			return f, false
		}
		f.blockers = []openapi.Blocker{{Code: oe.Code, Pointer: oe.Pointer}}
		return f, true
	}
	f.version = res.SourceVersion
	if len(res.Blockers) > 0 {
		f.blockers = res.Blockers
		return f, true
	}
	model, blockers, err := extsvc.Build(md.Registration(res.SourceVersion), res.Document)
	if err != nil {
		return f, false
	}
	if len(blockers) > 0 {
		f.blockers = blockers
		return f, true
	}
	for _, o := range model.Operations {
		if o.Active {
			f.active++
		}
	}
	return f, true
}

// blockerText is "<code> at <pointer>"; the root is named. A pointer into
// the converted document of a 2.0 source says so, as its places moved (for
// 3.0 and 3.2 the two pointers are the same text).
func blockerText(b openapi.Blocker, version string) string {
	where := b.Pointer
	if where == "" {
		where = "the document root"
	}
	text := string(b.Code) + " at " + where
	if b.Document && version == "2.0" {
		text += " of the converted document"
	}
	return text
}

func activeText(n int) string {
	if n == 1 {
		return "1 active operation"
	}
	return fmt.Sprintf("%d active operations", n)
}

// externalService reports c when it is a registration the dry run can read:
// each blocker, whatever the deploy's outcome, or the conversion of one the
// deploy accepts. It returns false otherwise (another type, a file the
// parser refuses, or a refusal other than conversion), and the generic
// classification runs.
func (v *MetadataView) externalService(c metadeploy.Checked) bool {
	cp := c.Component
	if cp.Type != extsvc.MetadataType || cp.Node == nil {
		return false
	}
	md, err := extsvc.ParseMetadata(cp.FullName, cp.Node)
	if err != nil {
		return false
	}
	f, ok := readService(md)
	if !ok {
		return false
	}
	item := Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName}
	if len(f.blockers) > 0 {
		for _, b := range f.blockers {
			it := item
			it.Classification, it.Severity, it.Code, it.Message = Unsupported, Blocker, "external-service-blocked", blockerText(b, f.version)
			v.add(it)
		}
		return true
	}
	if c.Outcome == metadeploy.OutcomeFailed {
		return false
	}
	item.Classification, item.Severity, item.Code = Supported, Info, "external-service-converted"
	item.Message = fmt.Sprintf("%s Source version %s, %s.", Codes[item.Code], f.version, activeText(f.active))
	v.add(item)
	return true
}
