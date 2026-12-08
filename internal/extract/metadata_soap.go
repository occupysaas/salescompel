package extract

import "encoding/xml"

// Request bodies. The envelope's default namespace is the metadata
// namespace, so the elements carry none of their own.

type describeMetadataReq struct {
	XMLName xml.Name `xml:"describeMetadata"`
	Version string   `xml:"asOfVersion"`
}

type listQuery struct {
	Type   string `xml:"type"`
	Folder string `xml:"folder,omitempty"`
}

type listMetadataReq struct {
	XMLName xml.Name  `xml:"listMetadata"`
	Queries listQuery `xml:"queries"`
	Version string    `xml:"asOfVersion"`
}

type packageType struct {
	Members []string `xml:"members"`
	Name    string   `xml:"name"`
}

type retrieveRequest struct {
	APIVersion    string        `xml:"apiVersion"`
	SinglePackage bool          `xml:"singlePackage"`
	Types         []packageType `xml:"unpackaged>types"`
}

type retrieveReq struct {
	XMLName xml.Name        `xml:"retrieve"`
	Request retrieveRequest `xml:"retrieveRequest"`
}

type checkRetrieveStatusReq struct {
	XMLName    xml.Name `xml:"checkRetrieveStatus"`
	ID         string   `xml:"asyncProcessId"`
	IncludeZip bool     `xml:"includeZip"`
}

// Response bodies.

type describeMetadataResp struct {
	Namespace string `xml:"result>organizationNamespace"`
	Objects   []struct {
		Name      string `xml:"xmlName"`
		InFolder  bool   `xml:"inFolder"`
		Directory string `xml:"directoryName"`
	} `xml:"result>metadataObjects"`
}

type listMetadataResp struct {
	Results []struct {
		FullName string `xml:"fullName"`
	} `xml:"result"`
}

type retrieveResp struct {
	ID string `xml:"result>id"`
}

type retrieveMessage struct {
	FileName string `xml:"fileName"`
	Problem  string `xml:"problem"`
}

type fileProperty struct {
	FileName string `xml:"fileName"`
	FullName string `xml:"fullName"`
	Type     string `xml:"type"`
}

type retrieveStatus struct {
	Done      bool              `xml:"result>done"`
	Status    string            `xml:"result>status"`
	ErrorMsg  string            `xml:"result>errorMessage"`
	ErrorCode string            `xml:"result>errorStatusCode"`
	Messages  []retrieveMessage `xml:"result>messages"`
	Files     []fileProperty    `xml:"result>fileProperties"`
	ZipFile   string            `xml:"result>zipFile"`
}
