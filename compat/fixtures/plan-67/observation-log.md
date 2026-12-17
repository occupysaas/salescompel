# Plan 67 observation log

Requests and responses from the reference trial org, 2026-12-16, API 66.0, in
the order they ran, against `P67_Probe` (versions 1–3; each `mode` input picks
one probe). Each entry is a label, the method and path, the request body, the
status line and the response body. Long runs of `x` are shortened to `x…(n)`.
The input-count probes (200, 201, 2000, 2001 inputs) and the 250-input
transaction probe ran outside this log; their results are in the record
(observations 9 and 10).

```text
### fdef
GET /services/data/v66.0/tooling/query?q=SELECT+Id,DeveloperName,ActiveVersionId,LatestVersionId+FROM+FlowDefinition+WHERE+DeveloperName='P67_Probe'

HTTP/1.1 200
{
  "size": 1,
  "totalSize": 1,
  "done": true,
  "queryLocator": null,
  "entityTypeName": "FlowDefinition",
  "records": [
    {
      "attributes": {
        "type": "FlowDefinition",
        "url": "/services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ"
      },
      "Id": "300i8000007fgiPAAQ",
      "DeveloperName": "P67_Probe",
      "ActiveVersionId": null,
      "LatestVersionId": "301i800000Dz9F0AAJ"
    }
  ]
}

### inactive-invoke
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"basic","inN":1,"inName":"a"}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "MISSING_RECORD",
        "message": "Action name not found: P67_Probe",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": null,
    "sortOrder": -1,
    "version": 1
  }
]

### unknown-invoke
POST /services/data/v66.0/actions/custom/flow/P67_Nope
{"inputs":[{}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Nope",
    "errors": [
      {
        "statusCode": "MISSING_RECORD",
        "message": "Action name not found: P67_Nope",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": null,
    "sortOrder": -1,
    "version": 1
  }
]

### rt-invoke
POST /services/data/v66.0/actions/custom/flow/P65_Obs4_QueryLoop
{"inputs":[{}]}
HTTP/1.1 400
[
  {
    "actionName": "P65_Obs4_QueryLoop",
    "errors": [
      {
        "statusCode": "MISSING_RECORD",
        "message": "Action name not found: P65_Obs4_QueryLoop",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": null,
    "sortOrder": -1,
    "version": 1
  }
]

### list
GET /services/data/v66.0/actions/custom/flow

HTTP/1.1 200
{
  "actions": [
    {
      "label": "Extract Promotion Key Value",
      "name": "OfferMgmt__ExtractPromotionKeyValue",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/OfferMgmt__ExtractPromotionKeyValue"
    },
    {
      "label": "Generate Offer Brief",
      "name": "OfferMgmt__GenerateOfferBrief",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/OfferMgmt__GenerateOfferBrief"
    },
    {
      "label": "Generate Promotion Brief",
      "name": "OfferMgmt__GeneratePromotionBrief",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/OfferMgmt__GeneratePromotionBrief"
    },
    {
      "label": "Offer Management: Get Brief Grounding Data",
      "name": "OfferMgmt__GetBriefGroundingData",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/OfferMgmt__GetBriefGroundingData"
    },
    {
      "label": "Create Summary Document",
      "name": "fsc_tearsheet_agent__CreateSummaryDoc",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/fsc_tearsheet_agent__CreateSummaryDoc"
    },
    {
      "label": "RRA DataCloud Entity Search Dynamic Flow",
      "name": "industries_rra__AIRR_DC_Dynamic",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/industries_rra__AIRR_DC_Dynamic"
    },
    {
      "label": "Create Quote",
      "name": "revcloud_self_serve__Create_Quote",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/revcloud_self_serve__Create_Quote"
    },
    {
      "label": "Get Product Information",
      "name": "revcloud_self_serve__GetProductInfo",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/revcloud_self_serve__GetProductInfo"
    },
    {
      "label": "Search Price Products",
      "name": "revcloud_self_serve__findPrdctsPricing",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/revcloud_self_serve__findPrdctsPricing"
    },
    {
      "label": "Get Partner Open Opportunities",
      "name": "revcloud_self_serve__getPartnerOpps",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/revcloud_self_serve__getPartnerOpps"
    },
    {
      "label": "Recurrence Schedule Flow",
      "name": "runtime_industries_recurrence__Schdlr",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/runtime_industries_recurrence__Schdlr"
    },
    {
      "label": "Create Sales Contact Record",
      "name": "sales_sfa_flows__CreateSalesContact",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sales_sfa_flows__CreateSalesContact"
    },
    {
      "label": "Create Sales Lead Record",
      "name": "sales_sfa_flows__CreateSalesLead",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sales_sfa_flows__CreateSalesLead"
    },
    {
      "label": "Create Sales Person Account Record",
      "name": "sales_sfa_flows__CreateSalesPA",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sales_sfa_flows__CreateSalesPA"
    },
    {
      "label": "Get Lead Activity Summary",
      "name": "sales_summaries__GetLeadActivitySum",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sales_summaries__GetLeadActivitySum"
    },
    {
      "label": "Summarize Related Records for Account",
      "name": "sales_summaries__SumRelaRecForAccount",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sales_summaries__SumRelaRecForAccount"
    },
    {
      "label": "Suites Case Summary",
      "name": "sales_summaries__SumRelaRecForCase",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sales_summaries__SumRelaRecForCase"
    },
    {
      "label": "Summarize Related Records for Contact",
      "name": "sales_summaries__SumRelaRecForContact",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sales_summaries__SumRelaRecForContact"
    },
    {
      "label": "Summarize Related Records for Opportunity",
      "name": "sales_summaries__SumRelaRecForOpp",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sales_summaries__SumRelaRecForOpp"
    },
    {
      "label": "Validate Segment Member",
      "name": "segmentation__validateSegmentMember",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/segmentation__validateSegmentMember"
    },
    {
      "label": "Get Related Record Details for a Voice Call",
      "name": "setup_service_plan__VCRelatedRecord",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/setup_service_plan__VCRelatedRecord"
    },
    {
      "label": "Deploy Data Kit Components",
      "name": "sfdatakit__DeployDataKitComponents",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sfdatakit__DeployDataKitComponents"
    },
    {
      "label": "Field Service Mobile: Generate Pre Work Brief",
      "name": "sfdc_fieldservice__GenPreWorkBrief",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sfdc_fieldservice__GenPreWorkBrief"
    },
    {
      "label": "Mine Utterances for Guided Troubleshooting",
      "name": "sfdc_fieldservice__MineUtterances",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sfdc_fieldservice__MineUtterances"
    },
    {
      "label": "Field Service Mobile: Modifiable Pre-Work Brief",
      "name": "sfdc_fieldservice__ModifyPWB",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/sfdc_fieldservice__ModifyPWB"
    },
    {
      "label": "Get CI Details",
      "name": "svc_itom_intelligence__GetCmdbCiDtls",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/svc_itom_intelligence__GetCmdbCiDtls"
    },
    {
      "label": "Search CIs",
      "name": "svc_itom_intelligence__SearchCiGrnd",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/svc_itom_intelligence__SearchCiGrnd"
    },
    {
      "label": "Delete CI",
      "name": "svc_itom_intelligence__SoftDelCmdbCi",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/svc_itom_intelligence__SoftDelCmdbCi"
    },
    {
      "label": "Update CI",
      "name": "svc_itom_intelligence__UpdateCmdbCi",
      "type": "FLOW",
      "url": "/services/data/v66.0/actions/custom/flow/svc_itom_intelligence__UpdateCmdbCi"
    }
  ]
}

### activate
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":1}}
HTTP/1.1 204


### describe
GET /services/data/v66.0/actions/custom/flow/P67_Probe

HTTP/1.1 200
{
  "actionErrorDetail": null,
  "allowsTransactionControl": false,
  "capabilityTypes": null,
  "category": null,
  "configurationEditor": null,
  "description": null,
  "genericTypes": null,
  "hasCallout": false,
  "iconId": null,
  "iconName": null,
  "inputs": [
    {
      "apexClass": null,
      "bytelength": 0,
      "configuration": false,
      "defaultValue": null,
      "description": null,
      "label": "acctId",
      "maxOccurs": 1,
      "name": "acctId",
      "picklistValues": null,
      "placeholderText": null,
      "required": false,
      "sObjectType": null,
      "setupReferenceType": null,
      "toolingType": null,
      "type": "STRING"
    },
    {
      "apexClass": null,
      "bytelength": 0,
      "configuration": false,
      "defaultValue": null,
      "description": null,
      "label": "failMe",
      "maxOccurs": 1,
      "name": "failMe",
      "picklistValues": null,
      "placeholderText": null,
      "required": false,
      "sObjectType": null,
      "setupReferenceType": null,
      "toolingType": null,
      "type": "BOOLEAN"
    },
    {
      "apexClass": null,
      "bytelength": 0,
      "configuration": false,
      "defaultValue": null,
      "description": null,
      "label": "inMaybe",
      "maxOccurs": 1,
      "name": "inMaybe",
      "picklistValues": null,
      "placeholderText": null,
      "required": false,
      "sObjectType": null,
      "setupReferenceType": null,
      "toolingType": null,
      "type": "STRING"
    },
    {
      "apexClass": null,
      "bytelength": 0,
      "configuration": false,
      "defaultValue": null,
      "description": null,
      "label": "inN",
      "maxOccurs": 1,
      "name": "inN",
      "picklistValues": null,
      "placeholderText": null,
      "required": false,
      "sObjectType": null,
      "setupReferenceType": null,
      "toolingType": null,
      "type": "DOUBLE"
    },
    {
      "apexClass": null,
      "bytelength": 0,
      "configuration": false,
      "defaultValue": null,
      "description": null,
      "label": "inName",
      "maxOccurs": 1,
      "name": "inName",
      "picklistValues": null,
      "placeholderText": null,
      "required": false,
      "sObjectType": null,
      "setupReferenceType": null,
      "toolingType": null,
      "type": "STRING"
    },
    {
      "apexClass": null,
      "bytelength": 0,
      "configuration": false,
      "defaultValue": null,
      "description": null,
      "label": "loops",
      "maxOccurs": 1,
      "name": "loops",
      "picklistValues": null,
      "placeholderText": null,
      "required": false,
      "sObjectType": null,
      "setupReferenceType": null,
      "toolingType": null,
      "type": "DOUBLE"
    },
    {
      "apexClass": null,
      "bytelength": 0,
      "configuration": false,
      "defaultValue": null,
      "description": null,
      "label": "mode",
      "maxOccurs": 1,
      "name": "mode",
      "picklistValues": null,
      "placeholderText": null,
      "required": false,
      "sObjectType": null,
      "setupReferenceType": null,
      "toolingType": null,
      "type": "STRING"
    },
    {
      "apexClass": null,
      "bytelength": 0,
      "configuration": false,
      "defaultValue": null,
      "description": null,
      "label": "name",
      "maxOccurs": 1,
      "name": "name",
      "picklistValues": null,
      "placeholderText": null,
      "required": false,
      "sObjectType": null,
      "setupReferenceType": null,
      "toolingType": null,
      "type": "STRING"
    }
  ],
  "invalidAction": false,
  "label": "P67 Probe",
  "methodDescription": "Executes the action.",
  "methodLabel": "Execute.",
  "methodName": "Execute.",
  "name": "P67_Probe",
  "outputs": [
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "counter",
      "maxOccurs": 1,
      "name": "counter",
      "picklistValues": null,
      "sobjectType": null,
      "type": "DOUBLE"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outEqualsEmpty",
      "maxOccurs": 1,
      "name": "outEqualsEmpty",
      "picklistValues": null,
      "sobjectType": null,
      "type": "BOOLEAN"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outFault",
      "maxOccurs": 1,
      "name": "outFault",
      "picklistValues": null,
      "sobjectType": null,
      "type": "STRING"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outFormula",
      "maxOccurs": 1,
      "name": "outFormula",
      "picklistValues": null,
      "sobjectType": null,
      "type": "DOUBLE"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outId",
      "maxOccurs": 1,
      "name": "outId",
      "picklistValues": null,
      "sobjectType": null,
      "type": "STRING"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outIsNull",
      "maxOccurs": 1,
      "name": "outIsNull",
      "picklistValues": null,
      "sobjectType": null,
      "type": "BOOLEAN"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outNullAdd",
      "maxOccurs": 1,
      "name": "outNullAdd",
      "picklistValues": null,
      "sobjectType": null,
      "type": "DOUBLE"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outSum",
      "maxOccurs": 1,
      "name": "outSum",
      "picklistValues": null,
      "sobjectType": null,
      "type": "DOUBLE"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outText",
      "maxOccurs": 1,
      "name": "outText",
      "picklistValues": null,
      "sobjectType": null,
      "type": "STRING"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": null,
      "label": "outTextAdd",
      "maxOccurs": 1,
      "name": "outTextAdd",
      "picklistValues": null,
      "sobjectType": null,
      "type": "STRING"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": "The current status of the flow interview.",
      "label": "Flow Interview Status",
      "maxOccurs": 1,
      "name": "Flow__InterviewStatus",
      "picklistValues": [
        {
          "active": true,
          "defaultValue": false,
          "label": "Created",
          "validFor": null,
          "value": "Created"
        },
        {
          "active": true,
          "defaultValue": false,
          "label": "Started",
          "validFor": null,
          "value": "Started"
        },
        {
          "active": true,
          "defaultValue": false,
          "label": "Finished",
          "validFor": null,
          "value": "Finished"
        },
        {
          "active": true,
          "defaultValue": false,
          "label": "Error",
          "validFor": null,
          "value": "Error"
        },
        {
          "active": true,
          "defaultValue": false,
          "label": "Waiting",
          "validFor": null,
          "value": "Waiting"
        },
        {
          "active": true,
          "defaultValue": false,
          "label": "NeedsCommit",
          "validFor": null,
          "value": "NeedsCommit"
        },
        {
          "active": true,
          "defaultValue": false,
          "label": "Paused",
          "validFor": null,
          "value": "Paused"
        }
      ],
      "sobjectType": null,
      "type": "PICKLIST"
    },
    {
      "additionalAttributes": null,
      "apexClass": null,
      "description": "GUID of the flow interview.",
      "label": "Flow Interview GUID",
      "maxOccurs": 1,
      "name": "Flow__InterviewGuid",
      "picklistValues": null,
      "sobjectType": null,
      "type": "STRING"
    }
  ],
  "standard": false,
  "systemGeneratedOuput": false,
  "targetEntityName": null,
  "type": "FLOW"
}

### basic
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"basic","inN":1.234,"inName":"Ann"},{"mode":"basic","inN":2,"inName":"Bo","inMaybe":""},{"mode":"basic","inN":3,"inMaybe":"z"}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": 1,
      "Flow__InterviewGuid": "82245a1977261838a09d4ffdf6b41a280e46295-54fa",
      "outFormula": 2.47,
      "outId": null,
      "outTextAdd": "x",
      "counter": null,
      "outIsNull": true,
      "outSum": 3.73,
      "outText": "Hello Ann, n=1.23",
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": true,
      "outNullAdd": 1,
      "Flow__InterviewGuid": "82255a1977261838a09d4ffdf6b41a280e46295-54fb",
      "outFormula": 4,
      "outId": null,
      "outTextAdd": "x",
      "counter": null,
      "outIsNull": false,
      "outSum": 4.5,
      "outText": "Hello Bo, n=2.00",
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": 1,
      "Flow__InterviewGuid": "82265a1977261838a09d4ffdf6b41a280e46295-54fc",
      "outFormula": 6,
      "outId": null,
      "outTextAdd": "x",
      "counter": null,
      "outIsNull": false,
      "outSum": 5.5,
      "outText": "Hello , n=3.00",
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### anchor
POST /services/data/v66.0/sobjects/Account
{"Name":"P67 Anchor"}
HTTP/1.1 201
{
  "id": "001i800000DzFkEAAV",
  "success": true,
  "errors": []
}

### q60x1
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"query","loops":60}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "73833526378f2356874c70542e511a28150a5cc-2b71",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 60,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### q60x2
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"query","loops":60},{"mode":"query","loops":60}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "52228ab34661cc8828d4b2a16d41a28185edb4-7790",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 60,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "52328ab34661cc8828d4b2a16d41a28185edb4-778f",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 60,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### q101x1
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"query","loops":101}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "LIMIT_EXCEEDED",
        "message": "<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": {
      "Flow__InterviewGuid": "792987c0acc09cf3dafa60b1b32c1a28188f2dd-723c",
      "Flow__InterviewStatus": "Error"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### q60_50
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"query","loops":60},{"mode":"query","loops":50}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "83651e5b2f051b64b41b14610a3d1a2811bb3b-d5a3",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 60,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "83661e5b2f051b64b41b14610a3d1a2811bb3b-d5a2",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 50,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### d100x1
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"dml","loops":100,"acctId":"001i800000DzFkEAAV"}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "73873526378f2356874c70542e511a28150a5cc-2b5d",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 100,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### d100x2
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"dml","loops":100,"acctId":"001i800000DzFkEAAV"},{"mode":"dml","loops":100,"acctId":"001i800000DzFkEAAV"}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "73883526378f2356874c70542e511a28150a5cc-2b5c",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 100,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "73893526378f2356874c70542e511a28150a5cc-2b5b",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 100,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### d151x1
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"dml","loops":151,"acctId":"001i800000DzFkEAAV"}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "LIMIT_EXCEEDED",
        "message": "<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": {
      "Flow__InterviewGuid": "909339a9bf1919c2021c1d6db4301a280d5f7f7-7abf",
      "Flow__InterviewStatus": "Error"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### desc
GET /services/data/v66.0/sobjects/Account/001i800000DzFkEAAV?fields=Description

HTTP/1.1 200
{
  "attributes": {
    "type": "Account",
    "url": "/services/data/v66.0/sobjects/Account/001i800000DzFkEAAV"
  },
  "Description": "99",
  "Id": "001i800000DzFkEAAV"
}

### d101x1
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"dml","loops":101,"acctId":"001i800000DzFkEAAV"}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "LIMIT_EXCEEDED",
        "message": "<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": {
      "Flow__InterviewGuid": "1930789d8994af0ee4ce760fd2f81a2816840e-94d2",
      "Flow__InterviewStatus": "Error"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### d150x1
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"dml","loops":150,"acctId":"001i800000DzFkEAAV"}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "LIMIT_EXCEEDED",
        "message": "<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": {
      "Flow__InterviewGuid": "465865e7e262a0c0ade4c4eca2a1a28185eab0-7851",
      "Flow__InterviewStatus": "Error"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### cf
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"createfail","name":"P67 CF1"},{"mode":"createfail","name":"P67 CF2","failMe":true},{"mode":"createfail","name":"P67 CF3"}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "73963526378f2356874c70542e511a28150a5cc-2b48",
      "outFormula": null,
      "outId": "001i800000DzGWeAAN",
      "outTextAdd": null,
      "counter": null,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "REQUIRED_FIELD_MISSING",
        "message": "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [Name]. You can look up ExceptionCode values in the SOAP API Developer Guide.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": {
      "Flow__InterviewGuid": "73943526378f2356874c70542e511a28150a5cc-2b4a",
      "Flow__InterviewStatus": "Error"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "73973526378f2356874c70542e511a28150a5cc-2b47",
      "outFormula": null,
      "outId": "001i800000DzGWfAAN",
      "outTextAdd": null,
      "counter": null,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### cfq
GET /services/data/v66.0/query?q=SELECT%20Name%20FROM%20Account%20WHERE%20Name%20LIKE%20%27P67%20CF%25%27%20ORDER%20BY%20Name

HTTP/1.1 200
{
  "totalSize": 2,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DzGWeAAN"
      },
      "Name": "P67 CF1"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DzGWfAAN"
      },
      "Name": "P67 CF3"
    }
  ]
}

### cfall
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"createfail","name":"P67 CG1","failMe":true}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "REQUIRED_FIELD_MISSING",
        "message": "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [Name]. You can look up ExceptionCode values in the SOAP API Developer Guide.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": {
      "Flow__InterviewGuid": "910939a9bf1919c2021c1d6db4301a280d5f7f7-7ada",
      "Flow__InterviewStatus": "Error"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### cgq
GET /services/data/v66.0/query?q=SELECT%20Name%20FROM%20Account%20WHERE%20Name%20LIKE%20%27P67%20CG%25%27

HTTP/1.1 200
{
  "totalSize": 0,
  "done": true,
  "records": []
}

### fault
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"fault","name":"P67 F1"},{"mode":"fault","name":"P67 Lx…(300)"},{"mode":"fault","name":"P67 F3"}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "82391e8da4667c74d114706b0f5c1a28119b1b2-1e52",
      "outFormula": null,
      "outId": "001i800000DyxfKAAR",
      "outTextAdd": null,
      "counter": null,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": "This error occurred when the flow tried to create records: STRING_TOO_LONG: Account Name: data value too large: P67 Lx…(300) (max length=255). You can look up ExceptionCode values in the <a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_concepts_core_data_objects.htm#'>SOAP API Developer Guide</a>.",
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "82401e8da4667c74d114706b0f5c1a28119b1b2-1e53",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": null,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outFault": null,
      "outEqualsEmpty": false,
      "outNullAdd": null,
      "Flow__InterviewGuid": "82411e8da4667c74d114706b0f5c1a28119b1b2-1e54",
      "outFormula": null,
      "outId": "001i800000DyxfLAAR",
      "outTextAdd": null,
      "counter": null,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### fq
GET /services/data/v66.0/query?q=SELECT%20Name%20FROM%20Account%20WHERE%20Name%20LIKE%20%27P67%20F%25%27%20OR%20Name%20LIKE%20%27P67%20A%25%27%20OR%20Name%20LIKE%20%27P67%20L%25%27%20ORDER%20BY%20Name

HTTP/1.1 200
{
  "totalSize": 9,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DyxfMAAR"
      },
      "Name": "P67 After"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DyxfOAAR"
      },
      "Name": "P67 After"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DyxfNAAR"
      },
      "Name": "P67 After"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DzFkEAAV"
      },
      "Name": "P67 Anchor"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DyxfKAAR"
      },
      "Name": "P67 F1"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DyxfLAAR"
      },
      "Name": "P67 F3"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DyxfHAAR"
      },
      "Name": "P67 First"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DyxfJAAR"
      },
      "Name": "P67 First"
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DyxfIAAR"
      },
      "Name": "P67 First"
    }
  ]
}

### activate2
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":2}}
HTTP/1.1 204


### mix60_60
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"query","loops":60},{"mode":"query2","loops":60}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "LIMIT_EXCEEDED",
        "message": "<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": {
      "Flow__InterviewGuid": "76273526378f2356874c70542e511a28150a5cc-2a2e",
      "Flow__InterviewStatus": "Error"
    },
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "UNKNOWN_EXCEPTION",
        "message": "This interview has been terminated as another interview in the same bulk execution request failed with the following error: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": {
      "Flow__InterviewGuid": "76283526378f2356874c70542e511a28150a5cc-2a2d",
      "Flow__InterviewStatus": "Error"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### q2_101
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"query2","loops":101}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outEqualsEmpty": false,
      "outFault": "Too many SOQL queries: 101",
      "outNullAdd": null,
      "Flow__InterviewGuid": "2243789d8994af0ee4ce760fd2f81a2816840e-9318",
      "outFormula": null,
      "outId": null,
      "outTextAdd": null,
      "counter": 100,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### activate3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204


### cnt
GET /services/data/v66.0/query?q=SELECT+COUNT()+FROM+Account+WHERE+Name='P67+After'

HTTP/1.1 200
{
  "totalSize": 3,
  "done": true,
  "records": []
}

### q2_101b
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"query2","loops":101}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outEqualsEmpty": false,
      "outFault": "Too many SOQL queries: 101",
      "outNullAdd": null,
      "Flow__InterviewGuid": "8426048d90ea83f770e6417edbef1a281874040-5832",
      "outFormula": null,
      "outTextAdd": null,
      "outId": null,
      "counter": 100,
      "outIsNull": false,
      "outSum": null,
      "outText": null,
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### cnt
GET /services/data/v66.0/query?q=SELECT+COUNT()+FROM+Account+WHERE+Name='P67+After'

HTTP/1.1 200
{
  "totalSize": 4,
  "done": true,
  "records": []
}

### deactivate
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204


### check
GET /services/data/v66.0/tooling/query?q=SELECT+ActiveVersionId+FROM+FlowDefinition+WHERE+DeveloperName='P67_Probe'

HTTP/1.1 200
{
  "size": 1,
  "totalSize": 1,
  "done": true,
  "queryLocator": null,
  "entityTypeName": "FlowDefinition",
  "records": [
    {
      "attributes": {
        "type": "FlowDefinition",
        "url": "/services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ"
      },
      "ActiveVersionId": null
    }
  ]
}

### act
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204


### in-unknown
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"basic","inN":1,"bogus":5}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "INVALID_INPUT",
        "message": "The flow doesn't have a variable with the name \"bogus\", or the variable isn't available for input.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": null,
    "sortOrder": -1,
    "version": 1
  }
]

### in-badtype
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"basic","inN":"abc"},{"mode":"basic","inN":2}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "INVALID_INPUT",
        "message": "The input parameter \"inN\" can't accept values of type String.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": null,
    "sortOrder": -1,
    "version": 1
  },
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outEqualsEmpty": false,
      "outFault": null,
      "outNullAdd": 1,
      "Flow__InterviewGuid": "96833526378f2356874c70542e511a28150a5cc-2065",
      "outFormula": 4,
      "outTextAdd": "x",
      "outId": null,
      "counter": null,
      "outIsNull": true,
      "outSum": 4.5,
      "outText": "Hello , n=2.00",
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### in-strnum
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"basic","inN":"4.5"}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "INVALID_INPUT",
        "message": "The input parameter \"inN\" can't accept values of type String.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": null,
    "sortOrder": -1,
    "version": 1
  }
]

### in-output
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"basic","inN":1,"outSum":9}]}
HTTP/1.1 400
[
  {
    "actionName": "P67_Probe",
    "errors": [
      {
        "statusCode": "INVALID_INPUT",
        "message": "The flow doesn't have a variable with the name \"outSum\", or the variable isn't available for input.",
        "fields": []
      }
    ],
    "expectedError": false,
    "invocationId": null,
    "isSuccess": false,
    "outcome": null,
    "outputValues": null,
    "sortOrder": -1,
    "version": 1
  }
]

### in-null
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[{"mode":"basic","inN":null,"inMaybe":null}]}
HTTP/1.1 200
[
  {
    "actionName": "P67_Probe",
    "errors": null,
    "expectedError": false,
    "invocationId": null,
    "isSuccess": true,
    "outcome": null,
    "outputValues": {
      "outEqualsEmpty": false,
      "outFault": null,
      "outNullAdd": 1,
      "Flow__InterviewGuid": "99435a1977261838a09d4ffdf6b41a280e46295-5daa",
      "outFormula": null,
      "outTextAdd": "x",
      "outId": null,
      "counter": null,
      "outIsNull": true,
      "outSum": 2.5,
      "outText": "Hello , n=",
      "Flow__InterviewStatus": "Finished"
    },
    "sortOrder": -1,
    "version": 1
  }
]

### in-empty
POST /services/data/v66.0/actions/custom/flow/P67_Probe
{"inputs":[]}
HTTP/1.1 200
[]

### deact
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204
```
