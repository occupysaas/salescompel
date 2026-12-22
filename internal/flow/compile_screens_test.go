package flow

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func registerScreens(t *testing.T) {
	registerTypeForTest(t, "Flow", "")
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "screens", "choices", "dynamicChoiceSets", "start", "recordCreates", "assignments", "decisions", "loops", "variables", "formulas")
}
func screenFlow(body string) string {
	return "<Flow><processType>Flow</processType><start/>" + body + "</Flow>"
}
func probe(t *testing.T, version string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/screens/" + version + "/P72_Probe.flow-meta.xml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func screenCatalog() *metadata.Snapshot {
	return &metadata.Snapshot{Objects: []metadata.Object{
		{Name: "Account", Fields: []metadata.Field{{Name: "Name", Type: "string"}, {Name: "Id", Type: "id"}, {Name: "Industry", Type: "picklist"}}},
		{Name: "Contact", Fields: []metadata.Field{{Name: "AccountId", Type: "reference", ReferenceTo: []string{"Account"}}}},
	}}
}
func screenGraph(t *testing.T, src string) *Graph {
	t.Helper()
	g, r := Compile(screenCatalog(), []byte(src))
	if !r.Supported {
		t.Fatal(r)
	}
	return g
}
func cleanProbe(t *testing.T) string {
	src := probe(t, "v2")
	for _, name := range []string{"Secret", "Who"} {
		src = regexp.MustCompile("<fields><name>"+name+"</name>.*?</fields>").ReplaceAllString(src, "")
	}
	return strings.Replace(src, " who={!Who.firstName}", "", 1)
}
func TestScreenProbesCompile(t *testing.T) {
	registerScreens(t)
	g := screenGraph(t, probe(t, "v1"))
	s := g.Nodes["S1"].Screen
	var names, kinds []string
	for _, f := range s.Fields {
		names = append(names, f.Name)
		kinds = append(kinds, string(f.Kind))
	}
	if !slices.Equal(names, strings.Fields("Intro Txt Num Day At Check Hidden Area Pick Radio Multi")) || !slices.Equal(kinds, strings.Fields("displayText text number date datetime checkbox text longText dropdown radio checkboxGroup")) || s.Back || s.Last || g.Nodes["S3"].Screen.Pause || !g.Nodes["S3"].Screen.Last || g.Nodes["S1"].Boundary() {
		t.Fatal(s)
	}
	if !s.Fields[1].Required || s.Fields[2].Type.Scale != 2 || s.Fields[2].Rule.Checked == nil || len(s.Fields[6].Visible) != 1 || !slices.Equal(s.Fields[8].Choices, []string{"Red", "Blue"}) || g.Choices["Blue"].Value.Literal == nil {
		t.Fatal(s)
	}
	_, r := Compile(screenCatalog(), []byte(probe(t, "v2")))
	if len(r.Reasons) != 2 {
		t.Fatal(r)
	}
	for i, want := range []string{"PasswordField", "flowruntime:name"} {
		if r.Reasons[i].Code != CodeUnsupportedOption || !strings.Contains(r.Reasons[i].Message, want) {
			t.Fatal(r)
		}
	}
	g = screenGraph(t, cleanProbe(t))
	if g.ChoiceSets["Accts"].Limit != 3 || g.ChoiceSets["Industries"].PicklistField != "Industry" || g.Nodes["S1"].Screen.Fields[0].Default.Literal == nil {
		t.Fatal(g)
	}
}
func TestScreenChoiceSetLimits(t *testing.T) {
	registerScreens(t)
	for _, tc := range []struct {
		limit string
		want  int
	}{{"", 200}, {"<limit>1</limit>", 1}, {"<limit>205</limit>", 200}, {"<limit>0</limit>", 0}} {
		src := strings.Replace(cleanProbe(t), "<limit>3</limit>", tc.limit, 1)
		g, r := Compile(screenCatalog(), []byte(src))
		if tc.want == 0 {
			if len(r.Reasons) != 1 || r.Reasons[0].Code != CodeUnsupportedOption || !strings.Contains(r.Reasons[0].Message, "limit") {
				t.Fatal(r)
			}
		} else if !r.Supported || g.ChoiceSets["Accts"].Limit != tc.want {
			t.Fatal(r, g)
		}
	}
}
func TestScreenFieldRefusals(t *testing.T) {
	registerScreens(t)
	src := cleanProbe(t)
	for _, tc := range []struct{ old, new, detail string }{
		{"LargeTextArea", "PasswordField", "PasswordField"}, {"LargeTextArea", "RegionContainer", "RegionContainer"}, {"LargeTextArea", "ObjectProvided", "ObjectProvided"},
		{"flowruntime:email", "flowruntime:address", "flowruntime:address"}, {"flowruntime:email", "flowruntime:fileUpload", "flowruntime:fileUpload"}, {"flowruntime:email", "flowruntime:datatable", "flowruntime:datatable"}, {"flowruntime:email", "flowruntime:name", "flowruntime:name"}, {"flowruntime:email", "custom:other", "custom:other"},
		{"<name>fieldApiName</name>", "<name>other</name>", "lookup.other"}, {"<fieldText>Text</fieldText>", "<unknown/>", "unknown"},
		{"<stringValue>AccountId</stringValue>", "<stringValue>Other</stringValue>", "Contact.Other"},
	} {
		t.Run(tc.detail, func(t *testing.T) {
			_, r := Compile(screenCatalog(), []byte(strings.Replace(src, tc.old, tc.new, 1)))
			code := CodeUnsupportedOption
			if tc.detail == "Contact.Other" {
				code = CodeInvalidReference
			}
			for _, reason := range r.Reasons {
				if reason.Code == code && strings.Contains(reason.Message, tc.detail) {
					return
				}
			}
			t.Fatal(r)
		})
	}
	snap := screenCatalog()
	snap.Objects[1].Fields[0].ReferenceTo = []string{"Account", "Contact"}
	_, report := Compile(snap, []byte(src))
	if len(report.Reasons) != 1 || report.Reasons[0].Code != CodeUnsupportedOption || !strings.Contains(report.Reasons[0].Message, "Contact.AccountId") {
		t.Fatal(report)
	}
	v1 := probe(t, "v1")
	for _, tc := range []struct{ old, new, detail string }{
		{"</choices>", "<userInput/></choices>", "userInput"}, {"WasVisited", "WasSet", "WasSet"}, {"WasVisited", "WasSelected", "WasSelected"}, {"<leftValueReference>S2", "<leftValueReference>Red", "WasVisited"},
	} {
		_, r := Compile(screenCatalog(), []byte(strings.Replace(v1, tc.old, tc.new, 1)))
		if len(r.Reasons) != 1 || r.Reasons[0].Code != CodeUnsupportedOption || !strings.Contains(r.Reasons[0].Message, tc.detail) {
			t.Fatal(r)
		}
	}
	screenGraph(t, strings.NewReplacer("<leftValueReference>S2", "<leftValueReference>Red", "WasVisited", "WasSelected").Replace(v1))
}
func TestScreenFieldReferences(t *testing.T) {
	registerScreens(t)
	const assign = "<assignments><name>A</name><assignmentItems><assignToReference>recordId</assignToReference><operator>Assign</operator><value><elementReference>%[1]s</elementReference></value></assignmentItems></assignments>"
	const decision = "<decisions><name>D</name><rules><conditions><leftValueReference>%[1]s</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>x</stringValue></rightValue></conditions></rules></decisions>"
	const formula = "<formulas><name>F</name><dataType>String</dataType><expression>{!%[1]s}</expression></formulas>"
	for _, ref := range []string{"Txt", "Look.recordId", "Mail.value"} {
		src := strings.Replace(cleanProbe(t), "</Flow>", fmt.Sprintf(assign+decision+formula, ref)+"</Flow>", 1)
		g := screenGraph(t, strings.Replace(src, "rec={!RecPick}", "{!"+ref+"}", 1))
		base, _, _ := strings.Cut(ref, ".")
		if g.Resources[ref] != g.Resources[base] || g.Resources[ref].Name != base || g.Resources[ref].Kind != ScreenInput {
			t.Fatalf("%s did not resolve to %s", ref, base)
		}
		for _, tc := range []struct{ old, new, code string }{{"<assignToReference>recordId", "<assignToReference>" + ref, CodeUnsupportedOption}, {"{!" + ref + "}</expression>", "{!Missing}</expression>", CodeInvalidReference}} {
			_, r := Compile(screenCatalog(), []byte(strings.Replace(src, tc.old, tc.new, 1)))
			if len(r.Reasons) != 1 || r.Reasons[0].Code != tc.code {
				t.Fatal(r)
			}
		}
	}
}
func TestScreenLast(t *testing.T) {
	registerScreens(t)
	const screen = "<screens><name>S</name><connector><targetReference>N</targetReference></connector></screens>"
	for _, next := range []string{
		"<decisions><name>N</name><rules><connector><targetReference>S</targetReference></connector></rules></decisions>",
		"<recordCreates><name>N</name><object>Account</object><faultConnector><targetReference>S</targetReference></faultConnector></recordCreates>",
		"<variables><name>Items</name><isCollection>true</isCollection><dataType>String</dataType></variables><loops><name>N</name><collectionReference>Items</collectionReference><nextValueConnector><targetReference>S</targetReference></nextValueConnector></loops>",
	} {
		s := screenGraph(t, screenFlow(screen+next)).Nodes["S"].Screen
		if s.Last || !s.Back || !s.Pause {
			t.Fatal(s)
		}
	}
}
func TestScreenOnlyInScreenFlow(t *testing.T) {
	registerScreens(t)
	_, r := Compile(nil, []byte(strings.Replace(screenFlow("<screens><name>S</name></screens>"), ">Flow<", ">AutoLaunchedFlow<", 1)))
	if len(r.Reasons) != 1 || r.Reasons[0].Code != CodeUnsupportedOption {
		t.Fatal(r)
	}
}
func activeScreenFixtures(t *testing.T) pgx.Tx {
	registerScreens(t)
	tx := ownerTx(t)
	recordCatalog(t, tx)
	for _, f := range []struct{ name, label, process string }{{"First", "Zulu", "Flow"}, {"Second", "Alpha", "Flow"}, {"Action", "Action", "AutoLaunchedFlow"}} {
		src := strings.Replace(screenFlow("<label>"+f.label+"</label>"), ">Flow<", ">"+f.process+"<", 1)
		if _, _, err := AddVersion(t.Context(), tx, f.name, []byte(src), "user"); err != nil {
			t.Fatal(err)
		}
		if r, err := Activate(t.Context(), tx, f.name, 1); err != nil || !r.Supported {
			t.Fatal(r, err)
		}
		if _, _, err := AddVersion(t.Context(), tx, f.name, []byte(strings.Replace(src, f.label, "Draft", 1)), "user"); err != nil {
			t.Fatal(err)
		}
	}
	return tx
}
func TestListActiveExcludesScreenFlows(t *testing.T) {
	ds, err := ListActive(t.Context(), activeScreenFixtures(t))
	if err != nil || len(ds) != 1 || ds[0].APIName != "Action" {
		t.Fatal(ds, err)
	}
}
func TestListActiveScreens(t *testing.T) {
	vs, err := ListActiveScreens(t.Context(), activeScreenFixtures(t))
	if err != nil || len(vs) != 2 || vs[0].Label != "Alpha" || vs[1].Label != "Zulu" || vs[0].Number != 1 {
		t.Fatal(vs, err)
	}
}

func TestScreenComponentRequiredParameter(t *testing.T) {
	registerScreens(t)
	for _, required := range []bool{false, true} {
		src := cleanProbe(t)
		if required {
			const marker = "<fieldType>ComponentInstance</fieldType>"
			src = strings.ReplaceAll(src, marker, marker+"<inputParameters><name>required</name><value><booleanValue>true</booleanValue></value></inputParameters>")
		}
		fields := screenGraph(t, src).Nodes["S1"].Screen.Fields
		for _, name := range []string{"Look", "Mail"} {
			i := slices.IndexFunc(fields, func(f ScreenField) bool { return f.Name == name })
			if i < 0 || fields[i].Required != required {
				t.Errorf("%s: want Required=%t", name, required)
			}
		}
	}
}

func TestScreenChoiceDefaults(t *testing.T) {
	registerScreens(t)
	const fixed = "<choices><name>Red</name><dataType>String</dataType><value><stringValue>red value</stringValue></value></choices>"
	const set = "<dynamicChoiceSets><name>Accts</name><dataType>String</dataType><object>Account</object><displayField>Name</displayField><valueField>Id</valueField></dynamicChoiceSets>"
	const selected = "<defaultSelectedChoiceReference>Red</defaultSelectedChoiceReference>"
	const operand = "<defaultValue><elementReference>Red</elementReference></defaultValue>"
	for _, tc := range []struct{ name, option, listed, code string }{
		{"selected", selected, "Red", ""}, {"operand", operand, "Red", ""},
		{"unlisted", selected, "Accts", CodeInvalidReference},
		{"set", strings.Replace(selected, "Red", "Accts", 1), "Accts", CodeInvalidReference},
		{"unknown", strings.Replace(selected, "Red", "Missing", 1), "Red", CodeInvalidReference},
		{"both", selected + operand, "Red", CodeUnsupportedOption},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := screenFlow("<screens><name>S</name><fields><name>P</name><fieldType>DropdownBox</fieldType><dataType>String</dataType>" + tc.option + "<choiceReferences>" + tc.listed + "</choiceReferences></fields></screens>" + fixed + set)
			g, r := Compile(screenCatalog(), []byte(src))
			if tc.code != "" {
				if len(r.Reasons) != 1 || r.Reasons[0].Code != tc.code {
					t.Fatal(r)
				}
				return
			}
			if !r.Supported {
				t.Fatal(r)
			}
			if d := g.Nodes["S"].Screen.Fields[0].Default; d == nil || *d != (Operand{Ref: "Red"}) {
				t.Fatal(d)
			}
		})
	}
}

func TestScreenFixedChoiceResources(t *testing.T) {
	registerScreens(t)
	const condition = "<conditions><leftValueReference>V</leftValueReference><operator>EqualTo</operator><rightValue><elementReference>Red</elementReference></rightValue></conditions>"
	src := screenFlow("<variables><name>V</name><dataType>String</dataType></variables>" +
		"<assignments><name>A</name><assignmentItems><assignToReference>V</assignToReference><operator>Assign</operator><value><elementReference>Red</elementReference></value></assignmentItems></assignments>" +
		"<decisions><name>D</name><rules>" + condition + "</rules></decisions>" +
		"<screens><name>S</name><fields><name>T</name><fieldType>DisplayText</fieldType><fieldText>{!Red}</fieldText><visibilityRule>" + condition + "</visibilityRule></fields></screens>" +
		"<formulas><name>F</name><dataType>String</dataType><expression>{!Red}</expression></formulas>" +
		"<choices><name>Red</name><choiceText>{!Red}</choiceText><dataType>String</dataType><value><stringValue>red value</stringValue></value></choices>")
	g := screenGraph(t, src)
	r, ch := g.Resources["Red"], g.Choices["Red"]
	if r == nil || r.Kind != "choices" || r.Type != ch.Type || r.Default != ch.Value || r.Default.Literal.Param() != "red value" {
		t.Fatalf("resource %#v, choice %#v", r, ch)
	}
	_, report := Compile(screenCatalog(), []byte(strings.Replace(src, "<assignToReference>V", "<assignToReference>Red", 1)))
	if len(report.Reasons) != 1 || report.Reasons[0].Code != CodeUnsupportedOption {
		t.Fatal(report)
	}
}

func TestScreenChoiceValueCycles(t *testing.T) {
	registerScreens(t)
	const choice = "<choices><name>%s</name><dataType>String</dataType><value><elementReference>%s</elementReference></value></choices>"
	const formula = "<formulas><name>F</name><dataType>String</dataType><expression>{!Red}</expression></formulas>"
	for _, body := range []string{fmt.Sprintf(choice, "Red", "Red"), fmt.Sprintf(choice, "Red", "Blue") + fmt.Sprintf(choice, "Blue", "F") + formula} {
		_, r := Compile(screenCatalog(), []byte(screenFlow(body)))
		if len(r.Reasons) != 1 || r.Reasons[0].Code != CodeInvalidReference || r.Reasons[0].Name != "Red" || !strings.Contains(r.Reasons[0].Message, "refers to itself") {
			t.Fatal(r)
		}
	}
}

func TestScreenFooterOptionsRefused(t *testing.T) {
	registerScreens(t)
	src := cleanProbe(t)
	first := "<allowFinish>true</allowFinish>"
	if !strings.Contains(src, first) || !strings.Contains(src, "<showFooter>true</showFooter>") {
		t.Fatal("probe lacks the options")
	}
	for _, option := range []string{"allowFinish", "showFooter"} {
		for _, tc := range []struct {
			name, value string
			ok          bool
		}{{"false", "false", false}, {"true", "true", true}} {
			t.Run(option+" "+tc.name, func(t *testing.T) {
				edited := regexp.MustCompile("<"+option+">true</"+option+">").ReplaceAllString(src, "<"+option+">"+tc.value+"</"+option+">")
				_, r := Compile(screenCatalog(), []byte(edited))
				if tc.ok {
					if !r.Supported {
						t.Fatal(r)
					}
					return
				}
				if r.Supported || len(r.Reasons) == 0 || r.Reasons[0].Code != CodeUnsupportedOption || !strings.Contains(r.Reasons[0].Message, option) {
					t.Fatal(r)
				}
			})
		}
		t.Run(option+" absent", func(t *testing.T) {
			edited := regexp.MustCompile("<"+option+">true</"+option+">").ReplaceAllString(src, "")
			if _, r := Compile(screenCatalog(), []byte(edited)); !r.Supported {
				t.Fatal(r)
			}
		})
	}
	edited := strings.ReplaceAll(src, "<showHeader>true</showHeader>", "<showHeader>false</showHeader>")
	if _, r := Compile(screenCatalog(), []byte(edited)); !r.Supported {
		t.Fatal(r)
	}
}
