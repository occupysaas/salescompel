package metadeploy

import (
	"testing"

	"salescompel/internal/flow"
)

// serviceFlowFile is an active flow that calls Pets.getPet with both its
// required inputs and keeps its outputs under the element name.
const serviceFlowFile = xmlHead + `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>Caller</label>` +
	`<processType>AutoLaunchedFlow</processType><status>Active</status>` +
	`<start><connector><targetReference>Call</targetReference></connector></start>` +
	`<actionCalls><name>Call</name><actionName>Pets.getPet</actionName><actionType>externalService</actionType>` +
	`<inputParameters><name>id</name><value><stringValue>7</stringValue></value></inputParameters>` +
	`<inputParameters><name>fields</name><value><stringValue>name</stringValue></value></inputParameters>` +
	`<storeOutputAutomatically>true</storeOutputAutomatically></actionCalls></Flow>`

// TestExternalServiceFlowBundle: a Named Credential, a registration and an
// active flow that calls one of its operations deploy in one go; the flow
// compiles against the registration validated in the same deploy (D105-15).
func TestExternalServiceFlowBundle(t *testing.T) {
	registerFlowUpdate(t)
	flow.Register("actionCalls")
	t.Cleanup(func() { flow.Unregister("actionCalls") })
	f := setup(t)
	f.Keys = credentialRing(t)
	files := credentialFiles()
	files[esPath("Pets")] = registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true))
	files["flows/Caller.flow"] = serviceFlowFile
	files["package.xml"] = manifestOf("ExternalCredential", "NamedCredential", externalServiceType, "Flow")
	r := f.deploy(archive(t, files), rollbackOnError)
	mustSucceed(t, r)
	if w := problems(messages(r, "Flow", "Caller"), "Warning"); len(w) != 0 {
		t.Fatalf("the flow was refused: %v", w)
	}
	if f.versions("Caller") != "1:Caller" || f.activeVersion("Caller") != 1 {
		t.Fatalf("stored %q, active %d", f.versions("Caller"), f.activeVersion("Caller"))
	}
	if f.serviceRevision("Pets") != 1 {
		t.Fatal("the registration was not stored")
	}
}
