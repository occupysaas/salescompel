package metadeploy

import (
	"errors"
	"strconv"

	"salescompel/internal/extsvc"
	"salescompel/internal/openapi"
)

// The deploy (externalService) and the conversion of rows stored before
// Plan 105 (external_services_convert.go) convert and model a registration's
// schema here, and build its write here, so both take a file the same way.

// serviceSchema is a registration's schema converted and modelled, with its
// operations entries checked against the model.
type serviceSchema struct {
	res   *openapi.Result
	model *extsvc.Model
}

// serviceFault is why a registration's schema is not taken. message is the
// deploy's failure text; codes are its codes and JSON pointers alone, for a
// log line. Neither quotes a value of the document or of the file.
type serviceFault struct {
	message string
	codes   []string
}

// codeAt is "<code> at <pointer>" for a log line, the root named. The
// pointer holds the document's own keys, which may hold control characters,
// so it is quoted.
func codeAt(code openapi.Code, pointer string) string {
	if pointer == "" {
		return string(code) + " at " + at(pointer)
	}
	return string(code) + " at " + strconv.Quote(pointer)
}

// blockerFault is the fault of blockers, each one named in codes.
func blockerFault(blockers []openapi.Blocker) *serviceFault {
	codes := make([]string, 0, len(blockers))
	for _, b := range blockers {
		codes = append(codes, codeAt(b.Code, b.Pointer))
	}
	return &serviceFault{message: blockerRefusal(blockers), codes: codes}
}

// convertService converts md's schema and models it, refusing a reader's
// error, a blocker of conversion or of the model, and an operations entry
// that names no operation of the model. md's Named Credential and the counts
// are the caller's to check. slot, when it holds one, is the caller's YAML
// decode slot (openapi.Slot); nil waits for a free one.
func convertService(md *extsvc.Metadata, slot *openapi.Slot) (*serviceSchema, *serviceFault) {
	res, err := openapi.Convert(md.Schema, openapi.Options{ServiceBinding: md.Binding, Slot: slot})
	if err != nil {
		code := "the schema could not be read"
		var oe *openapi.Error
		if errors.As(err, &oe) {
			code = codeAt(oe.Code, oe.Pointer)
		}
		return nil, &serviceFault{message: schemaRefusal(err), codes: []string{code}}
	}
	if len(res.Blockers) > 0 {
		return nil, blockerFault(res.Blockers)
	}
	model, blockers, err := extsvc.Build(md.Registration(res.SourceVersion), res.Document)
	if err != nil {
		return nil, &serviceFault{message: "In field: schema - the converted document could not be modelled",
			codes: []string{"the converted document could not be modelled"}}
	}
	if len(blockers) > 0 {
		return nil, blockerFault(blockers)
	}
	if err := md.CheckOperations(model); err != nil {
		// The message names the operation as the file does; the log names
		// the element only.
		return nil, &serviceFault{message: err.Error(), codes: []string{"field operations"}}
	}
	return &serviceSchema{res: res, model: model}, nil
}

// serviceWrite is the write of md with its converted schema sc: every
// operation of the model, active as the file says.
func serviceWrite(tenant, user string, md *extsvc.Metadata, sc *serviceSchema) extsvc.Write {
	ops := make([]extsvc.OperationSetting, 0, len(sc.model.Operations))
	for _, o := range sc.model.Operations {
		ops = append(ops, extsvc.OperationSetting{Name: o.Name, Active: o.Active})
	}
	w := extsvc.Write{Tenant: tenant, User: user, Name: md.Name, Label: md.Label, Description: md.Description}
	w.NamedCredential, w.ServiceBinding, w.Status, w.ProviderType = md.NamedCredential, md.ServiceBinding, md.Status, md.ProviderType
	w.SystemVersion, w.StoredFields, w.Operations = md.SystemVersion, md.Stored, ops
	w.Source, w.Document, w.SourceVersion, w.SourceFormat = md.Schema, sc.res.Document, sc.res.SourceVersion, sc.res.SourceFormat
	w.Properties, w.Notes = sc.model.Properties, sc.res.Notes
	w.Warnings = append(append([]openapi.Note(nil), sc.res.Warnings...), sc.model.Warnings...)
	return w
}
