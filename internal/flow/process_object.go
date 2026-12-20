package flow

import "encoding/xml"

// ProcessObject reads the trigger object even when a Workflow no longer compiles.
func ProcessObject(content []byte) string {
	var doc xmlOption
	if xml.Unmarshal(content, &doc) != nil {
		return ""
	}
	c := compiler{processMeta: processMetadata(&doc)}
	return c.processSetting("ObjectType", "stringValue")
}
