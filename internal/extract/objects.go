package extract

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Object is one extractable object: its columns, and its base64 fields,
// which are downloaded as files instead of written as column values.
type Object struct {
	Name   string
	Fields []string
	Base64 []string
	// Replicateable is the describe's replicateable property: whether the
	// source lists the object's deletions. Nil when the describe has none.
	Replicateable *bool
}

// skipSuffixes and skipNames are the final skip list (D47-01). They are
// matched case-sensitively on the API name.
var skipSuffixes = []string{
	"Share", "History", "Feed", "ChangeEvent", "__e", "__mdt", "__x", "__b", "Tag",
	"__dlm", "__dll", "ViewStat", "VoteStat",
}

var skipNames = map[string]bool{
	// Calculated in SalesCompel from opportunities and the calendar (Plan 81).
	"ForecastingItem": true, "Period": true,
	"ActiveFeatureLicenseMetric": true, "ActivePermSetLicenseMetric": true,
	"ActiveProfileMetric": true, "AuthSession": true, "BackgroundOperation": true,
	"ClientBrowser": true, "ConvDefDialogDailyMetric": true, "DeleteEvent": true,
	"LoginGeo": true, "LoginIp": true, "MobileSecurityUserMetric": true,
	"PackageLicense": true, "PermissionSetLicense": true, "SetupAuditTrail": true,
	"TenantUsageEntitlement": true, "UserLicense": true,
	// The running user's recently viewed list: per user, not data to move.
	"RecentlyViewed": true,
	// Flow metadata, not data: flows move as metadata (Plan 66).
	"FlowDefinitionView": true, "FlowVersionView": true,
	// Assignment rules, likewise: they move as metadata (Plan 76).
	"AssignmentRule": true,
	// Territory assignment rules, likewise (Plan 82).
	"ObjectTerritory2AssignmentRule": true, "ObjectTerritory2AssignmentRuleItem": true, "RuleTerritory2Association": true,
	// Approval processes move as metadata; their requests and history are
	// written by the engine and not moved (Plan 75, G75-08).
	"ProcessDefinition": true, "ProcessInstance": true, "ProcessInstanceStep": true,
	"ProcessInstanceWorkitem": true, "ProcessInstanceHistory": true, "ProcessInstanceNode": true,
	"ProcessNode": true,
	// Email templates move as metadata (Plan 79).
	"EmailTemplate": true,
}

func skipped(name string) bool {
	if skipNames[name] {
		return true
	}
	for _, s := range skipSuffixes {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return false
}

// ListObjects returns the queryable objects minus the skip list, sorted. An
// object whose describe-global entry has retrieveable present and false is
// skipped too (D47-02); a missing key never skips. When only is non-empty the
// result is those names (case-insensitive, in the org's spelling).
func ListObjects(ctx context.Context, c *Client, only []string) ([]string, error) {
	names, _, err := listObjects(ctx, c, only, "salesforce")
	return names, err
}

// listObjects is ListObjects for a source kind. For "salescompel" the load
// loads OpportunityHistory as data, so it is not skipped. dropped lists the
// queryable objects the skip list removed (only when only is empty), sorted.
func listObjects(ctx context.Context, c *Client, only []string, kind string) (names, dropped []string, err error) {
	var g struct {
		SObjects []struct {
			Name         string `json:"name"`
			Queryable    bool   `json:"queryable"`
			Retrieveable *bool  `json:"retrieveable"`
		} `json:"sobjects"`
	}
	if err := c.GetJSON(ctx, "sobjects", &g); err != nil {
		return nil, nil, err
	}
	for _, o := range g.SObjects {
		if !o.Queryable || (o.Retrieveable != nil && !*o.Retrieveable) {
			continue
		}
		if skipped(o.Name) && !(kind == "salescompel" && o.Name == "OpportunityHistory") {
			dropped = append(dropped, o.Name)
			continue
		}
		names = append(names, o.Name)
	}
	sort.Strings(names)
	sort.Strings(dropped)
	if len(only) == 0 {
		return names, dropped, nil
	}
	byLower := make(map[string]string, len(names))
	for _, n := range names {
		byLower[strings.ToLower(n)] = n
	}
	seen := map[string]bool{}
	var out []string
	for _, w := range only {
		n, ok := byLower[strings.ToLower(w)]
		if !ok {
			return nil, nil, fmt.Errorf("object %s is not extractable in this org", w)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out, nil, nil
}

// Describe returns the object's fields in describe order. Compound address
// and location fields are left out; base64 fields go to Base64.
func Describe(ctx context.Context, c *Client, name string) (Object, error) {
	var d struct {
		Replicateable *bool `json:"replicateable"`
		Fields        []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"fields"`
	}
	if err := c.GetJSON(ctx, "sobjects/"+name+"/describe", &d); err != nil {
		return Object{}, err
	}
	o := Object{Name: name, Replicateable: d.Replicateable}
	for _, f := range d.Fields {
		switch f.Type {
		case "address", "location":
		case "base64":
			o.Base64 = append(o.Base64, f.Name)
		default:
			o.Fields = append(o.Fields, f.Name)
		}
	}
	return o, nil
}
