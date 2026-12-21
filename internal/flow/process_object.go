package flow

import "encoding/xml"

// StoredProcessTrigger reads the save trigger even when an action no longer compiles.
func StoredProcessTrigger(content []byte) (object string, createOnly, hasWaits bool) {
	var doc xmlOption
	if xml.Unmarshal(content, &doc) != nil {
		return "", false, false
	}
	c := compiler{processMeta: processMetadata(&doc)}
	return c.processSetting("ObjectType", "stringValue"), c.processSetting("TriggerType", "stringValue") == "onCreateOnly", doc.child("waits") != nil
}
