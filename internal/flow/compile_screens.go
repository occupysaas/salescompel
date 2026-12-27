package flow

import (
	"slices"
	"strconv"
	"strings"

	"salescompel/internal/flow/value"
)

var inputKinds = map[string]FieldKind{"String": "text", "Number": "number", "Currency": "currency", "Boolean": "checkbox", "Date": "date", "DateTime": "datetime"}
var screenKinds = map[string]FieldKind{"LargeTextArea": "longText", "DisplayText": "displayText", "DropdownBox": "dropdown", "RadioButtons": "radio", "MultiSelectCheckboxes": "checkboxGroup", "MultiSelectPicklist": "multiselect"}

func fieldKind(e *xmlOption) FieldKind {
	switch e.field("fieldType") {
	case "InputField":
		return inputKinds[e.field("dataType")]
	case "ComponentInstance":
		ext, ok := strings.CutPrefix(e.field("extensionName"), "flowruntime:")
		if ok && listed("lookup email phone url toggle", ext) {
			return FieldKind(ext)
		}
		return ""
	default:
		return screenKinds[e.field("fieldType")]
	}
}
func fieldType(e *xmlOption, kind FieldKind) value.Type {
	t := value.Type{Kind: dataTypes[e.field("dataType")]}
	if kind == "toggle" {
		t.Kind = value.KBoolean
	}
	t.Scale, _ = strconv.Atoi(e.field("scale"))
	return t
}

// Declare fields independently of XML order so earlier screens, choices and
// formulas can refer to a later field. Keep refused names for diagnostics.
func (c *compiler) declareScreenFields(doc *xmlOption) {
	if c.g.ProcessType != "Flow" {
		return
	}
	c.refusedFields = map[string]bool{}
	for _, e := range doc.Children {
		name := e.field("name")
		if e.XMLName.Local == "recordCreates" && c.g.Nodes[name] != nil && e.field("storeOutputAutomatically") == "true" {
			c.g.Resources[name] = &Resource{Name: name, Kind: Constant, Type: value.Type{Kind: value.KString}}
		}
		if e.XMLName.Local != "screens" || !Supports("screens") {
			continue
		}
		c.element = e
		for _, f := range e.Children {
			if f.XMLName.Local != "fields" {
				continue
			}
			name := f.field("name")
			if name == "" || c.names[name] != "" {
				c.invalid(f, name)
				continue
			}
			c.names[name] = "screens" // the owning registered element kind
			k := fieldKind(f)
			if k == "" {
				c.refusedFields[name] = true
				continue
			}
			if k == "displayText" {
				continue
			}
			// Both spellings resolve to the same resource and stored answer name.
			r := &Resource{Name: name, Kind: ScreenInput, Type: fieldType(f, k)}
			c.g.Resources[name] = r
			if f.field("fieldType") == "ComponentInstance" {
				suffix := ".value"
				if k == "lookup" {
					suffix = ".recordId"
				}
				c.g.Resources[name+suffix] = r
			}
		}
	}
}
func (c *compiler) screen(e *xmlOption, n *Node) {
	flag := func(key string) bool { return e.child(key) == nil || c.recordBool(e, key) }
	s := &ScreenOp{Label: e.field("label"), PausedText: e.field("pausedText"), Back: flag("allowBack"), Pause: flag("allowPause")}
	// A screen without Finish or its footer would still get a Next button here: refuse it.
	for _, key := range []string{"allowFinish", "showFooter"} {
		if !flag(key) {
			c.unsupported(e.child(key), key)
		}
	}
	n.Next = c.connector(e, "connector")
	n.Screen = s
	for _, ch := range e.Children {
		switch ch.XMLName.Local {
		case "pausedText":
			s.PausedParts = c.parts(ch)
		case "fields":
			s.Fields = append(s.Fields, c.screenField(ch))
		}
	}
}
func (c *compiler) screenField(e *xmlOption) ScreenField {
	k := fieldKind(e)
	f := ScreenField{Name: e.field("name"), Kind: k, Type: fieldType(e, k)}
	if k == "" {
		key := "fieldType"
		switch e.field(key) {
		case "InputField":
			key = "dataType"
		case "ComponentInstance":
			key = "extensionName"
		}
		c.unsupported(e.at(key), e.field(key))
		return f
	}
	allowed := "name fieldType fieldText helpText visibilityRule styleProperties inputsOnNextNavToAssocScrn"
	component := e.field("fieldType") == "ComponentInstance"
	choice := listed("dropdown radio checkboxGroup multiselect", string(k))
	if k != "displayText" {
		allowed += " isRequired validationRule"
	}
	switch {
	case component:
		allowed += " extensionName inputParameters storeOutputAutomatically"
	case e.field("fieldType") == "InputField" || choice:
		allowed += " dataType defaultValue"
	case k == "longText":
		allowed += " defaultValue"
	}
	if choice {
		allowed += " choiceReferences defaultSelectedChoiceReference"
	}
	if k == "number" || k == "currency" {
		allowed += " scale"
	}
	c.schema(e, allowed)
	if !component {
		f.Required = c.recordBool(e, "isRequired")
	}
	if scale := e.child("scale"); scale != nil && listed(allowed, "scale") {
		if n, err := strconv.Atoi(e.field("scale")); err != nil || n < 0 || n > 18 {
			c.unsupported(scale, "scale")
		}
	}
	if choice {
		if _, ok := dataTypes[e.field("dataType")]; !ok || f.Type.Kind == value.KRecord {
			c.unsupported(e.at("dataType"), e.field("dataType"))
		}
	}
	for _, ch := range e.Children {
		switch ch.XMLName.Local {
		case "fieldText":
			if k == "displayText" {
				f.Text = c.parts(ch)
			} else {
				f.Label = c.parts(ch)
			}
		case "helpText":
			f.Help = c.parts(ch)
		case "defaultValue":
			f.Default = c.typedOperand(ch, f.Type)
		case "choiceReferences":
			ref := strings.TrimSpace(ch.Text)
			f.Choices = append(f.Choices, ref)
			c.choiceReference(ch, ref, f.Type)
		case "validationRule":
			if expr := ch.child("formulaExpression"); expr != nil {
				f.Rule = c.compileFormula(expr, value.Type{Kind: value.KBoolean})
			} else {
				c.unsupported(ch, "missing formulaExpression")
			}
			if msg := ch.child("errorMessage"); msg != nil {
				f.RuleMessage = c.parts(msg)
			}
		case "visibilityRule":
			rule := c.rule(ch)
			f.VisibleLogic = rule.ConditionLogic
			f.Visible = rule.Conditions
		}
	}
	if selected := e.child("defaultSelectedChoiceReference"); choice && selected != nil {
		name := strings.TrimSpace(selected.Text)
		switch {
		case e.child("defaultValue") != nil:
			c.unsupported(selected, "defaultSelectedChoiceReference with defaultValue")
		case c.g.Choices[name] == nil || !slices.Contains(f.Choices, name):
			c.invalid(selected, name)
		default:
			f.Default = &Operand{Ref: name}
		}
	}
	if component {
		c.component(e, &f)
	}
	return f
}
func (c *compiler) component(e *xmlOption, f *ScreenField) {
	if e.child("storeOutputAutomatically") != nil && !c.recordBool(e, "storeOutputAutomatically") {
		c.unsupported(e.at("storeOutputAutomatically"), "storeOutputAutomatically")
	}
	seen := map[string]bool{}
	for _, p := range e.Children {
		if p.XMLName.Local != "inputParameters" {
			continue
		}
		key := p.field("name")
		option := string(f.Kind) + "." + key
		allowed := "label required value"
		if f.Kind == "lookup" {
			allowed = "label required objectApiName fieldApiName recordId"
		}
		if seen[key] || !listed(allowed, key) {
			c.unsupported(p, option)
			continue
		}
		seen[key] = true
		v := p.child("value")
		if v == nil {
			c.unsupported(p, option)
			continue
		}
		switch key {
		case "recordId", "value":
			f.Default = c.typedOperand(v, f.Type)
		case "required":
			if len(v.Children) != 1 || v.child("booleanValue") == nil {
				c.unsupported(p, option)
			} else {
				f.Required = c.recordBool(v, "booleanValue")
			}
		default:
			if len(v.Children) != 1 || v.child("stringValue") == nil {
				c.unsupported(p, option)
				continue
			}
			s := v.child("stringValue")
			switch key {
			case "label":
				f.Label = c.parts(s)
			case "objectApiName":
				f.Object = strings.TrimSpace(s.Text)
			case "fieldApiName":
				f.LookupField = strings.TrimSpace(s.Text)
			}
		}
	}
	if f.Kind != "lookup" {
		return
	}
	if f.Object == "" || f.LookupField == "" {
		c.invalid(e, "lookup objectApiName/fieldApiName")
		return
	}
	if c.snap == nil {
		return
	}
	field, err := c.snap.Field(f.Object, f.LookupField)
	if err != nil {
		c.invalid(e, f.Object+"."+f.LookupField)
		return
	}
	if field.Type != "reference" || len(field.ReferenceTo) != 1 {
		c.unsupported(e, f.Object+"."+f.LookupField)
		return
	}
	obj, _ := c.snap.Object(f.Object)
	c.use(obj.Name, field.Name)
	f.Object = obj.Name
	f.LookupField = field.Name
}
