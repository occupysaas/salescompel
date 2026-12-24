package uiapi

// dataTypes maps a describe type to a Field's dataType in object info
// (D99-34). docs/compat/plan-99-ui-api-records.md lists the same table, and
// TestDataType keeps the two equal.
var dataTypes = map[string]string{
	"address":         "Address",
	"base64":          "Base64",
	"boolean":         "Boolean",
	"combobox":        "ComboBox",
	"currency":        "Currency",
	"date":            "Date",
	"datetime":        "DateTime",
	"double":          "Double",
	"email":           "Email",
	"encryptedstring": "EncryptedString",
	"id":              "Id",
	"int":             "Int",
	"location":        "Location",
	"multipicklist":   "MultiPicklist",
	"percent":         "Percent",
	"phone":           "Phone",
	"picklist":        "Picklist",
	"reference":       "Reference",
	"string":          "String",
	"textarea":        "TextArea",
	"time":            "Time",
	"url":             "Url",
}

// DataType gives the UI API dataType of a describe type, or "" for a type
// the table does not know.
func DataType(describeType string) string { return dataTypes[describeType] }
