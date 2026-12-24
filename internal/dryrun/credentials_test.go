package dryrun

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

// credentialChecked is a credential component as Check returns it: its facts
// read, its outcome set.
func credentialChecked(t *testing.T, kind, name, xml string, outcome metadeploy.Outcome) metadeploy.Checked {
	t.Helper()
	n, err := mdapi.ParseTree(name, []byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	cp := mdapi.Component{Type: kind, FullName: name, FileName: name, Node: n}
	c := metadeploy.Checked{Component: cp, Outcome: outcome, Credential: metadeploy.CheckCredential(cp)}
	if outcome == metadeploy.OutcomeFailed {
		c.Messages = []mdapi.DeployMessage{{ComponentType: kind, FullName: name, Problem: "refused"}}
	}
	return c
}

// TestCredentialItems: D104-11. A refused part is credential-part-unsupported
// and names the part; a credential whose secrets go into Setup is
// credential-secrets-needed; any other is the plain applied item.
func TestCredentialItems(t *testing.T) {
	t.Parallel()
	principal := "<externalCredentialParameters><parameterName>P</parameterName><parameterType>NamedPrincipal</parameterType></externalCredentialParameters>"
	ext := func(protocol, extra string) string {
		return "<ExternalCredential><label>E</label><authenticationProtocol>" + protocol + "</authenticationProtocol>" + extra + "</ExternalCredential>"
	}
	legacy := func(extra string) string {
		return "<NamedCredential><label>L</label><endpoint>https://l.example.com</endpoint><protocol>Password</protocol>" + extra + "</NamedCredential>"
	}
	tests := []struct {
		name     string
		c        func(*testing.T) metadeploy.Checked
		class    Class
		sev      Severity
		code     string
		contains string
	}{
		{"refused part", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "NamedCredential", "N", "<NamedCredential><label>N</label><namedCredentialType>PrivateEndpoint</namedCredentialType></NamedCredential>", metadeploy.OutcomeFailed)
		}, Unsupported, Blocker, "credential-part-unsupported", "PrivateEndpoint"},
		{"refused protocol", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "ExternalCredential", "E", ext("AwsSv4", ""), metadeploy.OutcomeFailed)
		}, Unsupported, Blocker, "credential-part-unsupported", "AwsSv4"},
		{"basic", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "ExternalCredential", "E", ext("Basic", principal), metadeploy.OutcomeApplied)
		}, Supported, Warning, "credential-secrets-needed", ""},
		{"oauth", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "ExternalCredential", "E", ext("Oauth", "<externalCredentialParameters><parameterName>V</parameterName><parameterType>AuthProtocolVariant</parameterType><parameterValue>ClientCredentialsClientSecret</parameterValue></externalCredentialParameters><externalCredentialParameters><parameterName>U</parameterName><parameterType>AuthProviderUrl</parameterType><parameterValue>https://t.example.com/token</parameterValue></externalCredentialParameters>"), metadeploy.OutcomeApplied)
		}, Supported, Warning, "credential-secrets-needed", ""},
		{"custom with principal", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "ExternalCredential", "E", ext("Custom", principal), metadeploy.OutcomeApplied)
		}, Supported, Warning, "credential-secrets-needed", ""},
		{"custom without principal", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "ExternalCredential", "E", ext("Custom", ""), metadeploy.OutcomeApplied)
		}, Supported, Info, "", appliedMessage},
		{"no authentication", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "ExternalCredential", "E", ext("NoAuthentication", principal), metadeploy.OutcomeApplied)
		}, Supported, Info, "", appliedMessage},
		{"legacy password not sent", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "NamedCredential", "L", legacy(""), metadeploy.OutcomeApplied)
		}, Supported, Warning, "credential-secrets-needed", ""},
		{"legacy password sent", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "NamedCredential", "L", legacy("<password>x</password>"), metadeploy.OutcomeApplied)
		}, Supported, Info, "", appliedMessage},
		{"invalid file", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "NamedCredential", "N", "<NamedCredential><label>N</label></NamedCredential>", metadeploy.OutcomeFailed)
		}, Unsupported, Blocker, "metadata-refused", "refused"},
		{"other failure", func(t *testing.T) metadeploy.Checked {
			return credentialChecked(t, "NamedCredential", "L", legacy(""), metadeploy.OutcomeFailed)
		}, Unsupported, Blocker, "metadata-refused", "refused"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.c(t)
			v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
			if len(v.Items) != 1 {
				t.Fatalf("items %+v", v.Items)
			}
			it := v.Items[0]
			if it.Classification != tc.class || it.Severity != tc.sev || it.Code != tc.code || it.Message == "" || !strings.Contains(it.Message, tc.contains) {
				t.Fatalf("item = %+v", it)
			}
		})
	}
}
