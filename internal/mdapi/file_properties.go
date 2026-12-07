package mdapi

import "encoding/xml"

// Retrieve and listMetadata use the same properties, but only the list result
// includes namespacePrefix (even when the prefix is empty).
func (p FileProperties) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	type plain FileProperties
	if start.Name.Local != "fileProperties" {
		return e.EncodeElement(plain(p), start)
	}
	return e.EncodeElement(struct {
		plain
		NamespacePrefix *string `xml:"namespacePrefix,omitempty"`
	}{plain: plain(p)}, start)
}
