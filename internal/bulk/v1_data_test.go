package bulk

import (
	"strings"
	"testing"
)

func TestV1ToCSV(t *testing.T) {
	const ns = `xmlns="http://www.force.com/2009/06/asyncapi/dataload"`
	cases := []struct {
		name string
		ct   string
		in   string
		want string // "" means the input is kept
		le   string
		rows int
	}{
		{name: "csv", ct: V1CSV, in: "Name,Industry\nA,one\nB,two\n", want: "", le: "LF"},
		{name: "csv crlf", ct: V1CSV, in: "Name,Industry\r\nA,one\r\n", want: "", le: "CRLF"},
		{name: "xml", ct: V1XML,
			in:   `<sObjects ` + ns + `><sObject><Name>A</Name><Description>x</Description></sObject><sObject><Name>B</Name><Industry>i</Industry></sObject></sObjects>`,
			want: "Name,Description,Industry\nA,x,\nB,,i\n", le: "LF", rows: 2},
		{name: "json", ct: V1JSON,
			in:   `[{"Name":"A","Ext__c":"1"},{"Name":"B"}]`,
			want: "Name,Ext__c\nA,1\nB,\n", le: "LF", rows: 2},
		{name: "json values", ct: V1JSON,
			in:   `[{"A":null,"B":true,"C":12.5,"D":{"E":"x"},"F":["y"]}]`,
			want: "A,B,C,D,F\n#N/A,true,12.5,\"{\"\"E\"\":\"\"x\"\"}\",\"[\"\"y\"\"]\"\n", le: "LF", rows: 1},
		{name: "json null clears, absent stays empty", ct: V1JSON,
			in:   `[{"Name":"A","Phone":null},{"Name":"B"}]`,
			want: "Name,Phone\nA,#N/A\nB,\n", le: "LF", rows: 2},
		{name: "xml xsi nil", ct: V1XML,
			in: `<sObjects ` + ns + ` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><sObject><Name>A</Name>` +
				`<Phone xsi:nil="true"/></sObject></sObjects>`,
			want: "Name,Phone\nA,#N/A\n", le: "LF", rows: 1},
		{name: "xml nested", ct: V1XML,
			in:   `<sObjects ` + ns + `><sObject><Name>A</Name><Owner><Name>O</Name></Owner></sObject></sObjects>`,
			want: "Name,Owner\nA,\"{\"\"Name\"\":\"\"O\"\"}\"\n", le: "LF", rows: 1},
		{name: "xml escaped", ct: V1XML,
			in:   `<sObjects ` + ns + `><sObject><Name>A, "B" &amp; C</Name></sObject></sObjects>`,
			want: "Name\n\"A, \"\"B\"\" & C\"\n", le: "LF", rows: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, le, rows, e := V1ToCSV([]byte(c.in), c.ct)
			if e != nil {
				t.Fatal(e)
			}
			want := c.want
			if want == "" {
				want = c.in
			}
			if string(out) != want || le != c.le || rows != c.rows {
				t.Fatalf("got %q %s %d, want %q %s %d", out, le, rows, want, c.le, c.rows)
			}
		})
	}
}

func TestV1ToCSVFaults(t *testing.T) {
	cases := []struct{ name, ct, in, want string }{
		{"bad json", V1JSON, `{"Name":"A"}`, "The batch must be a JSON array of objects"},
		{"empty json", V1JSON, `[]`, "The batch has no records"},
		{"bad xml", V1XML, `<sObjects><sObject>`, "Failed to parse XML"},
		{"no objects", V1XML, `<sObjects xmlns="x"></sObjects>`, "The batch has no records"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, _, e := V1ToCSV([]byte(c.in), c.ct)
			be, ok := e.(*Error)
			if !ok || !strings.Contains(be.Message, c.want) {
				t.Fatalf("got %v, want %q", e, c.want)
			}
		})
	}
}

func TestV1TooManyRecords(t *testing.T) {
	var b strings.Builder
	b.WriteString(`[`)
	for i := 0; i < V1MaxBatchRecords+1; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"Name":"x"}`)
	}
	b.WriteString(`]`)
	_, _, _, e := V1ToCSV([]byte(b.String()), V1JSON)
	be, ok := e.(*Error)
	if !ok || be.Code != "ExceededQuota" {
		t.Fatalf("got %v, want ExceededQuota", e)
	}
}
