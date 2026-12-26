package extsvc

import (
	"bytes"
	"encoding/json"
	"errors"

	"salescompel/internal/openapi"
)

// jsonObject is a JSON object whose members keep their order.
type jsonObject []jsonMember

// jsonMember is one member of a jsonObject.
type jsonMember struct {
	key   string
	value any
}

// MarshalJSON writes the members in order.
func (o jsonObject) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(m.key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(m.value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// object returns the schema s as a JSON object. An object with no
// properties has no "properties" key.
func (s *inferred) object() jsonObject {
	o := jsonObject{{"type", s.typ}}
	if s.format != "" {
		o = append(o, jsonMember{"format", s.format})
	}
	switch {
	case s.typ == "object" && len(s.props) > 0:
		props := make(jsonObject, 0, len(s.props))
		for _, p := range s.props {
			props = append(props, jsonMember{p.name, p.schema.object()})
		}
		o = append(o, jsonMember{"properties", props})
	case s.typ == "array":
		o = append(o, jsonMember{"items", s.items.object()})
	}
	return o
}

// jsonContent returns the application/json content of the schema s.
func jsonContent(s *inferred) jsonObject {
	return jsonObject{{"application/json", jsonObject{{"schema", s.object()}}}}
}

// calloutDocument returns the document of the checked form f; method is the
// path item key.
func calloutDocument(f CalloutForm, method string, vars []string, req, resp *inferred) jsonObject {
	var params []any
	for _, v := range vars {
		params = append(params, jsonObject{
			{"name", v}, {"in", "path"}, {"required", true}, {"schema", jsonObject{{"type", "string"}}},
		})
	}
	for _, q := range f.Query {
		s, _ := calloutScalar(q.Type)
		params = append(params, jsonObject{
			{"name", q.Name}, {"in", "query"}, {"required", q.Required}, {"schema", s.object()},
		})
	}
	op := jsonObject{{"operationId", f.Label}}
	if len(params) > 0 {
		op = append(op, jsonMember{"parameters", params})
	}
	if req != nil {
		op = append(op, jsonMember{"requestBody", jsonObject{{"required", true}, {"content", jsonContent(req)}}})
	}
	op = append(op, jsonMember{"responses", jsonObject{
		{"2XX", jsonObject{{"description", "Success"}, {"content", jsonContent(resp)}}},
	}})
	return jsonObject{
		{"openapi", "3.2.0"},
		{"info", jsonObject{{"title", f.Label}, {"version", "1"}}},
		{"paths", jsonObject{{f.Path, jsonObject{{method, op}}}}},
	}
}

// checkInferred converts doc and builds its model, refusing the first
// error or blocker, and a model that is not one active operation.
func checkInferred(f CalloutForm, doc []byte) error {
	res, err := openapi.Convert(doc, openapi.Options{})
	if err != nil {
		var oe *openapi.Error
		if errors.As(err, &oe) {
			return inferErr(string(oe.Code), "document", oe.Pointer)
		}
		return inferErr(InferDocument, "document", "")
	}
	if len(res.Blockers) > 0 {
		return inferErr(string(res.Blockers[0].Code), "document", res.Blockers[0].Pointer)
	}
	m, blockers, err := Build(Registration{
		Name: f.Service, NamedCredential: f.NamedCredential, ProviderType: "SchemaInferred",
		SourceVersion: res.SourceVersion, Active: map[string]bool{CalloutOperationName(f.Label): true},
	}, res.Document)
	if err != nil {
		return inferErr(InferDocument, "document", "")
	}
	if len(blockers) > 0 {
		return inferErr(string(blockers[0].Code), "document", blockers[0].Pointer)
	}
	if len(m.Operations) != 1 || !m.Operations[0].Active {
		return inferErr(InferDocument, "document", "")
	}
	return nil
}
