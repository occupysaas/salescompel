package mdapi

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func date(d *time.Time, layout string) any {
	if d == nil {
		return nil
	}
	return d.UTC().Format(layout)
}

const restDate = "2006-01-02T15:04:05.000-0700"
const soapDate = "2006-01-02T15:04:05.000Z"

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func position(i int) any {
	if i == 0 {
		return nil
	}
	return i
}

func count(i *int) any {
	if i == nil {
		return nil
	}
	return *i
}

func messages(ms []DeployMessage) []map[string]any {
	out := make([]map[string]any, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.rest())
	}
	return out
}

func array[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (d DeployDetails) rest() map[string]any {
	t := d.RunTestResult
	return map[string]any{"componentFailures": messages(d.ComponentFailures),
		"componentSuccesses": messages(d.ComponentSuccesses),
		"retrieveResult":     d.RetrieveResult,
		"runTestResult": map[string]any{"apexLogId": nullable(t.ApexLogID),
			"codeCoverage":         array(t.CodeCoverage),
			"codeCoverageWarnings": array(t.CodeCoverageWarnings),
			"failures":             array(t.Failures),
			"flowCoverage":         array(t.FlowCoverage),
			"flowCoverageWarnings": array(t.FlowCoverageWarnings),
			"numFailures":          t.NumFailures,
			"numTestsRun":          t.NumTestsRun,
			"successes":            array(t.Successes),
			"totalTime":            t.TotalTime,
		},
	}
}

func (m DeployMessage) rest() map[string]any {
	out := map[string]any{
		"changed":       m.Changed,
		"columnNumber":  position(m.ColumnNumber),
		"componentType": m.ComponentType,
		"created":       m.Created,
		"createdDate":   date(m.CreatedDate, restDate),
		"deleted":       m.Deleted,
		"fileName":      m.FileName,
		"fullName":      m.FullName,
		"id":            nullable(m.ID),
		"lineNumber":    position(m.LineNumber),
		"problem":       nullable(m.Problem),
		"problemType":   nullable(m.ProblemType),
		"success":       m.Success,
	}
	return out
}

func (r DeployResult) REST() map[string]any {
	out := map[string]any{
		"canceledBy":               nullable(r.CanceledBy),
		"canceledByName":           nullable(r.CanceledByName),
		"checkOnly":                r.CheckOnly,
		"completedDate":            date(r.CompletedDate, restDate),
		"createdBy":                nullable(r.CreatedBy),
		"createdByName":            nullable(r.CreatedByName),
		"createdDate":              date(r.CreatedDate, restDate),
		"deployExtensionResults":   r.DeployExtensionResults,
		"details":                  nil,
		"done":                     r.Done,
		"errorMessage":             nullable(r.ErrorMessage),
		"errorStatusCode":          nullable(r.ErrorStatusCode),
		"id":                       r.ID,
		"ignoreWarnings":           r.IgnoreWarnings,
		"lastModifiedDate":         date(r.LastModifiedDate, restDate),
		"notifications":            r.Notifications,
		"numberComponentErrors":    count(r.NumberComponentErrors),
		"numberComponentsDeployed": count(r.NumberComponentsDeployed),
		"numberComponentsTotal":    count(r.NumberComponentsTotal),
		"numberFiles":              count(r.NumberFiles),
		"numberTestErrors":         count(r.NumberTestErrors),
		"numberTestsCompleted":     count(r.NumberTestsCompleted),
		"numberTestsTotal":         count(r.NumberTestsTotal),
		"rollbackOnError":          r.RollbackOnError,
		"runTestsEnabled":          r.RunTestsEnabled,
		"startDate":                date(r.StartDate, restDate),
		"stateDetail":              nullable(r.StateDetail),
		"status":                   r.Status,
		"success":                  r.Success,
		"zipSize":                  count(r.ZipSize),
	}
	if r.Details != nil {
		out["details"] = r.Details.rest()
	}
	if r.Done {
		out["notifications"] = array(r.Notifications)
		out["deployExtensionResults"] = array(r.DeployExtensionResults)
	}
	return out
}

type resultXML struct{ strings.Builder }

func (w *resultXML) element(key string, value any) {
	if value == nil {
		return
	}
	w.WriteString("<" + key + ">" + escape(fmt.Sprint(value)) + "</" + key + ">")
}

func (w *resultXML) details(d *DeployDetails) {
	w.WriteString("<details>")
	for _, m := range d.ComponentFailures {
		w.message("componentFailures", m)
	}
	for _, m := range d.ComponentSuccesses {
		w.message("componentSuccesses", m)
	}
	if d.RetrieveResult != nil {
		e := xml.NewEncoder(w)
		_ = e.EncodeElement(d.RetrieveResult, xml.StartElement{Name: xml.Name{Local: "retrieveResult"}})
	}
	w.WriteString("<runTestResult>")
	w.element("numFailures", d.RunTestResult.NumFailures)
	w.element("numTestsRun", d.RunTestResult.NumTestsRun)
	w.element("totalTime", strconv.FormatFloat(d.RunTestResult.TotalTime, 'f', 1, 64))
	w.WriteString("</runTestResult></details>")
}

func (w *resultXML) message(tag string, m DeployMessage) {
	w.WriteString("<" + tag + ">")
	w.element("changed", m.Changed)
	w.element("columnNumber", position(m.ColumnNumber))
	w.element("componentType", m.ComponentType)
	w.element("created", m.Created)
	w.element("createdDate", date(m.CreatedDate, soapDate))
	w.element("deleted", m.Deleted)
	w.element("fileName", m.FileName)
	w.element("fullName", m.FullName)
	w.element("id", nullable(m.ID))
	w.element("lineNumber", position(m.LineNumber))
	w.element("problem", nullable(m.Problem))
	w.element("problemType", nullable(m.ProblemType))
	w.element("success", m.Success)
	w.WriteString("</" + tag + ">")
}

func (r DeployResult) SOAP(includeDetails bool) []byte {
	var w resultXML
	w.WriteString("<result>")
	w.element("canceledBy", nullable(r.CanceledBy))
	w.element("canceledByName", nullable(r.CanceledByName))
	w.element("checkOnly", r.CheckOnly)
	w.element("completedDate", date(r.CompletedDate, soapDate))
	w.element("createdBy", nullable(r.CreatedBy))
	w.element("createdByName", nullable(r.CreatedByName))
	w.element("createdDate", date(r.CreatedDate, soapDate))
	for _, v := range r.DeployExtensionResults {
		w.element("deployExtensionResults", v)
	}
	if includeDetails && r.Details != nil {
		w.details(r.Details)
	}
	w.element("done", r.Done)
	w.element("errorMessage", nullable(r.ErrorMessage))
	w.element("errorStatusCode", nullable(r.ErrorStatusCode))
	w.element("id", nullable(r.ID))
	w.element("ignoreWarnings", r.IgnoreWarnings)
	w.element("lastModifiedDate", date(r.LastModifiedDate, soapDate))
	for _, v := range r.Notifications {
		w.element("notifications", v)
	}
	w.element("numberComponentErrors", count(r.NumberComponentErrors))
	w.element("numberComponentsDeployed", count(r.NumberComponentsDeployed))
	w.element("numberComponentsTotal", count(r.NumberComponentsTotal))
	w.element("numberFiles", count(r.NumberFiles))
	w.element("numberTestErrors", count(r.NumberTestErrors))
	w.element("numberTestsCompleted", count(r.NumberTestsCompleted))
	w.element("numberTestsTotal", count(r.NumberTestsTotal))
	w.element("rollbackOnError", r.RollbackOnError)
	w.element("runTestsEnabled", r.RunTestsEnabled)
	w.element("startDate", date(r.StartDate, soapDate))
	w.element("stateDetail", nullable(r.StateDetail))
	w.element("status", r.Status)
	w.element("success", r.Success)
	w.element("zipSize", count(r.ZipSize))
	w.WriteString("</result>")
	return []byte(w.String())
}
