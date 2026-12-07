package mdapi

import (
	"encoding/xml"
	"time"
)

type DeployOptions struct {
	AllowMissingFiles bool     `xml:"allowMissingFiles" json:"allowMissingFiles"`
	AutoUpdatePackage bool     `xml:"autoUpdatePackage" json:"autoUpdatePackage"`
	CheckOnly         bool     `xml:"checkOnly" json:"checkOnly"`
	IgnoreWarnings    bool     `xml:"ignoreWarnings" json:"ignoreWarnings"`
	PerformRetrieve   bool     `xml:"performRetrieve" json:"performRetrieve"`
	PurgeOnDelete     bool     `xml:"purgeOnDelete" json:"purgeOnDelete"`
	RollbackOnError   bool     `xml:"rollbackOnError" json:"rollbackOnError"`
	RunTests          []string `xml:"runTests" json:"runTests"`
	SinglePackage     bool     `xml:"singlePackage" json:"singlePackage"`
	TestLevel         string   `xml:"testLevel" json:"testLevel"`
}

type RetrieveRequest struct {
	APIVersion    string   `xml:"apiVersion" json:"apiVersion"`
	PackageNames  []string `xml:"packageNames" json:"packageNames"`
	SinglePackage bool     `xml:"singlePackage" json:"singlePackage"`
	SpecificFiles []string `xml:"specificFiles" json:"specificFiles"`
	Unpackaged    Package  `xml:"unpackaged" json:"unpackaged"`
}

type RetrieveMessage struct {
	FileName string `xml:"fileName" json:"fileName"`
	Problem  string `xml:"problem" json:"problem"`
}

type RetrieveResult struct {
	Done            bool              `xml:"done" json:"done"`
	ErrorMessage    string            `xml:"errorMessage,omitempty" json:"errorMessage"`
	ErrorStatusCode string            `xml:"errorStatusCode,omitempty" json:"errorStatusCode"`
	FileProperties  []FileProperties  `xml:"fileProperties" json:"fileProperties"`
	ID              string            `xml:"id" json:"id"`
	Messages        []RetrieveMessage `xml:"messages" json:"messages"`
	Status          string            `xml:"status" json:"status"`
	Success         bool              `xml:"success" json:"success"`
	ZipFile         string            `xml:"zipFile" json:"zipFile"`
}

type FileProperties struct {
	CreatedByID        string `xml:"createdById" json:"createdById"`
	CreatedByName      string `xml:"createdByName" json:"createdByName"`
	CreatedDate        string `xml:"createdDate" json:"createdDate"`
	FileName           string `xml:"fileName" json:"fileName"`
	FullName           string `xml:"fullName" json:"fullName"`
	ID                 string `xml:"id" json:"id"`
	LastModifiedByID   string `xml:"lastModifiedById" json:"lastModifiedById"`
	LastModifiedByName string `xml:"lastModifiedByName" json:"lastModifiedByName"`
	LastModifiedDate   string `xml:"lastModifiedDate" json:"lastModifiedDate"`
	ManageableState    string `xml:"manageableState,omitempty" json:"manageableState"`
	NamespacePrefix    string `xml:"namespacePrefix" json:"namespacePrefix"`
	Type               string `xml:"type" json:"type"`
}

type DescribeMetadataResult struct {
	MetadataObjects       []MetadataObject `xml:"metadataObjects" json:"metadataObjects"`
	OrganizationNamespace string           `xml:"organizationNamespace" json:"organizationNamespace"`
	PartialSaveAllowed    bool             `xml:"partialSaveAllowed" json:"partialSaveAllowed"`
	TestRequired          bool             `xml:"testRequired" json:"testRequired"`
}

type MetadataObject struct {
	ChildXMLNames []string `xml:"childXmlNames" json:"childXmlNames"`
	DirectoryName string   `xml:"directoryName" json:"directoryName"`
	InFolder      bool     `xml:"inFolder" json:"inFolder"`
	MetaFile      bool     `xml:"metaFile" json:"metaFile"`
	Suffix        string   `xml:"suffix" json:"suffix"`
	XMLNameValue  string   `xml:"xmlName" json:"xmlName"`
}

type ListQuery struct {
	Folder string `xml:"folder" json:"folder"`
	Type   string `xml:"type" json:"type"`
}

type DeployResult struct {
	CanceledBy               string         `xml:"canceledBy" json:"canceledBy"`
	CanceledByName           string         `xml:"canceledByName" json:"canceledByName"`
	CheckOnly                bool           `xml:"checkOnly" json:"checkOnly"`
	CompletedDate            *time.Time     `xml:"completedDate" json:"completedDate"`
	CreatedBy                string         `xml:"createdBy" json:"createdBy"`
	CreatedByName            string         `xml:"createdByName" json:"createdByName"`
	CreatedDate              *time.Time     `xml:"createdDate" json:"createdDate"`
	DeployExtensionResults   []string       `xml:"deployExtensionResults" json:"deployExtensionResults"`
	Details                  *DeployDetails `xml:"details" json:"details"`
	Done                     bool           `xml:"done" json:"done"`
	ErrorMessage             string         `xml:"errorMessage,omitempty" json:"errorMessage"`
	ErrorStatusCode          string         `xml:"errorStatusCode,omitempty" json:"errorStatusCode"`
	ID                       string         `xml:"id" json:"id"`
	IgnoreWarnings           bool           `xml:"ignoreWarnings" json:"ignoreWarnings"`
	LastModifiedDate         *time.Time     `xml:"lastModifiedDate" json:"lastModifiedDate"`
	Notifications            []string       `xml:"notifications" json:"notifications"`
	NumberComponentErrors    *int           `xml:"numberComponentErrors" json:"numberComponentErrors"`
	NumberComponentsDeployed *int           `xml:"numberComponentsDeployed" json:"numberComponentsDeployed"`
	NumberComponentsTotal    *int           `xml:"numberComponentsTotal" json:"numberComponentsTotal"`
	NumberFiles              *int           `xml:"numberFiles" json:"numberFiles"`
	NumberTestErrors         *int           `xml:"numberTestErrors" json:"numberTestErrors"`
	NumberTestsCompleted     *int           `xml:"numberTestsCompleted" json:"numberTestsCompleted"`
	NumberTestsTotal         *int           `xml:"numberTestsTotal" json:"numberTestsTotal"`
	RollbackOnError          bool           `xml:"rollbackOnError" json:"rollbackOnError"`
	RunTestsEnabled          bool           `xml:"runTestsEnabled" json:"runTestsEnabled"`
	StartDate                *time.Time     `xml:"startDate" json:"startDate"`
	StateDetail              string         `xml:"stateDetail" json:"stateDetail"`
	Status                   string         `xml:"status" json:"status"`
	Success                  bool           `xml:"success" json:"success"`
	ZipSize                  *int           `xml:"zipSize" json:"zipSize"`
}

type DeployMessage struct {
	Changed       bool       `xml:"changed" json:"changed"`
	ColumnNumber  int        `xml:"columnNumber" json:"columnNumber"`
	ComponentType string     `xml:"componentType" json:"componentType"`
	Created       bool       `xml:"created" json:"created"`
	CreatedDate   *time.Time `xml:"createdDate" json:"createdDate"`
	Deleted       bool       `xml:"deleted" json:"deleted"`
	FileName      string     `xml:"fileName" json:"fileName"`
	FullName      string     `xml:"fullName" json:"fullName"`
	ID            string     `xml:"id" json:"id"`
	LineNumber    int        `xml:"lineNumber" json:"lineNumber"`
	Problem       string     `xml:"problem" json:"problem"`
	ProblemType   string     `xml:"problemType" json:"problemType"`
	Success       bool       `xml:"success" json:"success"`
}

type DeployDetails struct {
	ComponentFailures  []DeployMessage `xml:"componentFailures" json:"componentFailures"`
	ComponentSuccesses []DeployMessage `xml:"componentSuccesses" json:"componentSuccesses"`
	RetrieveResult     *RetrieveResult `xml:"retrieveResult" json:"retrieveResult"`
	RunTestResult      RunTestResult   `xml:"runTestResult" json:"runTestResult"`
}

type RunTestResult struct {
	ApexLogID            string   `xml:"apexLogId" json:"apexLogId"`
	CodeCoverage         []string `xml:"codeCoverage" json:"codeCoverage"`
	CodeCoverageWarnings []string `xml:"codeCoverageWarnings" json:"codeCoverageWarnings"`
	Failures             []string `xml:"failures" json:"failures"`
	FlowCoverage         []string `xml:"flowCoverage" json:"flowCoverage"`
	FlowCoverageWarnings []string `xml:"flowCoverageWarnings" json:"flowCoverageWarnings"`
	NumFailures          int      `xml:"numFailures" json:"numFailures"`
	NumTestsRun          int      `xml:"numTestsRun" json:"numTestsRun"`
	Successes            []string `xml:"successes" json:"successes"`
	TotalTime            float64  `xml:"totalTime" json:"totalTime"`
}

// MarshalXML emits the explicit nil zipFile required by checkRetrieveStatus.
func (r RetrieveResult) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	type plain RetrieveResult
	type zipElement struct {
		Nil  string `xml:"http://www.w3.org/2001/XMLSchema-instance nil,attr,omitempty"`
		Text string `xml:",chardata"`
	}
	zip := zipElement{Text: r.ZipFile}
	if zip.Text == "" {
		zip.Nil = "true"
	}
	return e.EncodeElement(struct {
		plain
		ZipFile zipElement `xml:"zipFile"`
	}{plain(r), zip}, start)
}
