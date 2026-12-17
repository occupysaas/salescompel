# Plan 68 observation log

Requests and responses from the reference trial org, 2026-12-17, API 66.0, in the order
they ran. Each entry is a label, the method and path, the request body and the
status line and body of the response (headers trimmed).

```text
### activate P65_Obs1_BeforeSave v2
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":2}}
HTTP/1.1 204

### activate P65_Obs2_OppStage v2
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":2}}
HTTP/1.1 204

### activate P65_Obs4_QueryLoop v2
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":2}}
HTTP/1.1 204

### order1 create (A none, B 5, C 1500)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 O1","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003dZ4DAAU",
  "success": true,
  "errors": []
}

### order1 read
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZ4DAAU?fields=Name,P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZ4DAAU"
  },
  "Name": "P68 O1",
  "P68Tag__c": "BAC",
  "Id": "006i8000003dZ4DAAU"
}

### activate P65_Obs2_OppStage v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### activate P65_Obs1_BeforeSave v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 403
[
  {
    "message": "Invalid version number: 3",
    "errorCode": "INVALID_INPUT",
    "fields": []
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### order2 create (A none activated after B none, C 5)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 O2","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003dZ7RAAU",
  "success": true,
  "errors": []
}

### activate P65_Obs1_BeforeSave v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs1_BeforeSave v2
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":2}}
HTTP/1.1 204

### order2 read (A none, B none activated before A, C 5; record created before A reactivated)
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZ7RAAU?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZ7RAAU"
  },
  "P68Tag__c": "CAB",
  "Id": "006i8000003dZ7RAAU"
}

### order3 create (A none re-activated after B none, C 5)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 O3","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003dZAfAAM",
  "success": true,
  "errors": []
}

### order3 read
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZAfAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZAfAAM"
  },
  "P68Tag__c": "CBA",
  "Id": "006i8000003dZAfAAM"
}

### activate P65_Obs2_OppStage v4
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### activate P65_Obs1_BeforeSave v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### order4 create (A 5 label Z, B 5, C 5; activated C, B, A)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 O4","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003dZDtAAM",
  "success": true,
  "errors": []
}

### order4 read
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZDtAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZDtAAM"
  },
  "P68Tag__c": "ABC",
  "Id": "006i8000003dZDtAAM"
}

### activate P65_Obs5_SelfUpdate v2
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":2}}
HTTP/1.1 204

### entry and create e
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E and e","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"e"}
HTTP/1.1 201
{
  "id": "006i8000003dZH7AAM",
  "success": true,
  "errors": []
}

### entry and read create-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZH7AAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZH7AAM"
  },
  "P68Tag__c": "ABCE",
  "Id": "006i8000003dZH7AAM"
}

### entry and update 006i8000003dZH7AAM still-meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZH7AAM
{"Amount":20}
HTTP/1.1 204

### entry and read after-update-still-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZH7AAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZH7AAM"
  },
  "P68Tag__c": "ABCEABCE",
  "Id": "006i8000003dZH7AAM"
}

### entry and update 006i8000003dZH7AAM still-meets-nothing-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZH7AAM
{"Description":"x"}
HTTP/1.1 204

### entry and read after-update-still-meets-desc-only
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZH7AAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZH7AAM"
  },
  "P68Tag__c": "ABCEABCEABCE",
  "Id": "006i8000003dZH7AAM"
}

### entry and create x
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E and x","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"x"}
HTTP/1.1 201
{
  "id": "006i8000003dZIjAAM",
  "success": true,
  "errors": []
}

### entry and read create-fails
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZIjAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZIjAAM"
  },
  "P68Tag__c": "ABC",
  "Id": "006i8000003dZIjAAM"
}

### entry and update 006i8000003dZIjAAM fails-to-meets
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZIjAAM
{"P68Mode__c":"e"}
HTTP/1.1 204

### entry and read after-update-fails-to-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZIjAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZIjAAM"
  },
  "P68Tag__c": "ABCABCE",
  "Id": "006i8000003dZIjAAM"
}

### entry and update 006i8000003dZIjAAM meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZIjAAM
{"P68Mode__c":"e","Amount":30}
HTTP/1.1 204

### entry and read after-update-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZIjAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZIjAAM"
  },
  "P68Tag__c": "ABCABCEABCE",
  "Id": "006i8000003dZIjAAM"
}

### activate P65_Obs5_SelfUpdate v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs5_SelfUpdate v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### entry andreq create e
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E andreq e","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"e"}
HTTP/1.1 201
{
  "id": "006i8000003dTSuAAM",
  "success": true,
  "errors": []
}

### entry andreq read create-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dTSuAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dTSuAAM"
  },
  "P68Tag__c": "ABCE",
  "Id": "006i8000003dTSuAAM"
}

### entry andreq update 006i8000003dTSuAAM still-meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dTSuAAM
{"Amount":20}
HTTP/1.1 204

### entry andreq read after-update-still-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dTSuAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dTSuAAM"
  },
  "P68Tag__c": "ABCEABC",
  "Id": "006i8000003dTSuAAM"
}

### entry andreq update 006i8000003dTSuAAM still-meets-nothing-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dTSuAAM
{"Description":"x"}
HTTP/1.1 204

### entry andreq read after-update-still-meets-desc-only
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dTSuAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dTSuAAM"
  },
  "P68Tag__c": "ABCEABCABC",
  "Id": "006i8000003dTSuAAM"
}

### entry andreq create x
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E andreq x","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"x"}
HTTP/1.1 201
{
  "id": "006i8000003dZNZAA2",
  "success": true,
  "errors": []
}

### entry andreq read create-fails
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZNZAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZNZAA2"
  },
  "P68Tag__c": "ABC",
  "Id": "006i8000003dZNZAA2"
}

### entry andreq update 006i8000003dZNZAA2 fails-to-meets
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZNZAA2
{"P68Mode__c":"e"}
HTTP/1.1 204

### entry andreq read after-update-fails-to-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZNZAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZNZAA2"
  },
  "P68Tag__c": "ABCABCE",
  "Id": "006i8000003dZNZAA2"
}

### entry andreq update 006i8000003dZNZAA2 meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZNZAA2
{"P68Mode__c":"e","Amount":30}
HTTP/1.1 204

### entry andreq read after-update-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZNZAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZNZAA2"
  },
  "P68Tag__c": "ABCABCEABC",
  "Id": "006i8000003dZNZAA2"
}

### activate P65_Obs5_SelfUpdate v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs5_SelfUpdate v4
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### entry custom create e
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E custom e","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"e"}
HTTP/1.1 201
{
  "id": "006i8000003dZPBAA2",
  "success": true,
  "errors": []
}

### entry custom read create-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZPBAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZPBAA2"
  },
  "P68Tag__c": "ABCE",
  "Id": "006i8000003dZPBAA2"
}

### entry custom update 006i8000003dZPBAA2 still-meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZPBAA2
{"Amount":20}
HTTP/1.1 204

### entry custom read after-update-still-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZPBAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZPBAA2"
  },
  "P68Tag__c": "ABCEABCE",
  "Id": "006i8000003dZPBAA2"
}

### entry custom update 006i8000003dZPBAA2 still-meets-nothing-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZPBAA2
{"Description":"x"}
HTTP/1.1 204

### entry custom read after-update-still-meets-desc-only
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZPBAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZPBAA2"
  },
  "P68Tag__c": "ABCEABCEABCE",
  "Id": "006i8000003dZPBAA2"
}

### entry custom create x
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E custom x","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"x"}
HTTP/1.1 201
{
  "id": "006i8000003dZQnAAM",
  "success": true,
  "errors": []
}

### entry custom read create-fails
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZQnAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZQnAAM"
  },
  "P68Tag__c": "ABC",
  "Id": "006i8000003dZQnAAM"
}

### entry custom update 006i8000003dZQnAAM fails-to-meets
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZQnAAM
{"P68Mode__c":"e"}
HTTP/1.1 204

### entry custom read after-update-fails-to-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZQnAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZQnAAM"
  },
  "P68Tag__c": "ABCABCE",
  "Id": "006i8000003dZQnAAM"
}

### entry custom update 006i8000003dZQnAAM meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZQnAAM
{"P68Mode__c":"e","Amount":30}
HTTP/1.1 204

### entry custom read after-update-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZQnAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZQnAAM"
  },
  "P68Tag__c": "ABCABCEABCE",
  "Id": "006i8000003dZQnAAM"
}

### activate P65_Obs5_SelfUpdate v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs5_SelfUpdate v5
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":5}}
HTTP/1.1 204

### entry formula create e
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E formula e","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"e"}
HTTP/1.1 201
{
  "id": "006i8000003dZSPAA2",
  "success": true,
  "errors": []
}

### entry formula read create-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZSPAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZSPAA2"
  },
  "P68Tag__c": "ABC",
  "Id": "006i8000003dZSPAA2"
}

### entry formula update 006i8000003dZSPAA2 still-meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZSPAA2
{"Amount":20}
HTTP/1.1 204

### entry formula read after-update-still-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZSPAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZSPAA2"
  },
  "P68Tag__c": "ABCABCE",
  "Id": "006i8000003dZSPAA2"
}

### entry formula update 006i8000003dZSPAA2 still-meets-nothing-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZSPAA2
{"Description":"x"}
HTTP/1.1 204

### entry formula read after-update-still-meets-desc-only
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZSPAA2?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZSPAA2"
  },
  "P68Tag__c": "ABCABCEABC",
  "Id": "006i8000003dZSPAA2"
}

### entry formula create x
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E formula x","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"x"}
HTTP/1.1 201
{
  "id": "006i8000003dZU1AAM",
  "success": true,
  "errors": []
}

### entry formula read create-fails
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZU1AAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZU1AAM"
  },
  "P68Tag__c": "ABC",
  "Id": "006i8000003dZU1AAM"
}

### entry formula update 006i8000003dZU1AAM fails-to-meets
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZU1AAM
{"P68Mode__c":"e"}
HTTP/1.1 204

### entry formula read after-update-fails-to-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZU1AAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZU1AAM"
  },
  "P68Tag__c": "ABCABC",
  "Id": "006i8000003dZU1AAM"
}

### entry formula update 006i8000003dZU1AAM meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZU1AAM
{"P68Mode__c":"e","Amount":30}
HTTP/1.1 204

### entry formula read after-update-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZU1AAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZU1AAM"
  },
  "P68Tag__c": "ABCABCABCE",
  "Id": "006i8000003dZU1AAM"
}

### activate P65_Obs5_SelfUpdate v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs5_SelfUpdate v6
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":6}}
HTTP/1.1 204

### entry formulareq create e
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E formulareq e","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"e"}
HTTP/1.1 201
{
  "id": "006i8000003dZLyAAM",
  "success": true,
  "errors": []
}

### entry formulareq read create-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZLyAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZLyAAM"
  },
  "P68Tag__c": "ABCE",
  "Id": "006i8000003dZLyAAM"
}

### entry formulareq update 006i8000003dZLyAAM still-meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZLyAAM
{"Amount":20}
HTTP/1.1 204

### entry formulareq read after-update-still-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZLyAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZLyAAM"
  },
  "P68Tag__c": "ABCEABC",
  "Id": "006i8000003dZLyAAM"
}

### entry formulareq update 006i8000003dZLyAAM still-meets-nothing-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dZLyAAM
{"Description":"x"}
HTTP/1.1 204

### entry formulareq read after-update-still-meets-desc-only
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dZLyAAM?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dZLyAAM"
  },
  "P68Tag__c": "ABCEABCABC",
  "Id": "006i8000003dZLyAAM"
}

### entry formulareq create x
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 E formulareq x","StageName":"Prospecting","CloseDate":"2027-01-31","Amount":10,"P68Mode__c":"x"}
HTTP/1.1 201
{
  "id": "006i8000003dU7nAAE",
  "success": true,
  "errors": []
}

### entry formulareq read create-fails
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dU7nAAE?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dU7nAAE"
  },
  "P68Tag__c": "ABC",
  "Id": "006i8000003dU7nAAE"
}

### entry formulareq update 006i8000003dU7nAAE fails-to-meets
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dU7nAAE
{"P68Mode__c":"e"}
HTTP/1.1 204

### entry formulareq read after-update-fails-to-meets
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dU7nAAE?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dU7nAAE"
  },
  "P68Tag__c": "ABCABCE",
  "Id": "006i8000003dU7nAAE"
}

### entry formulareq update 006i8000003dU7nAAE meets-amount-changed
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dU7nAAE
{"P68Mode__c":"e","Amount":30}
HTTP/1.1 204

### entry formulareq read after-update-meets-amount-changed
GET /services/data/v66.0/sobjects/Opportunity/006i8000003dU7nAAE?fields=P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dU7nAAE"
  },
  "P68Tag__c": "ABCABCEABC",
  "Id": "006i8000003dU7nAAE"
}

### activate P65_Obs5_SelfUpdate v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### refused customErrors activate
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### refused customErrors create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R customErrors","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 400
[
  {
    "message": "P68 custom error",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused loops activate
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### refused loops create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R loops","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 400
[
  {
    "message": "P68 custom error",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused assignReadOnly activate
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### refused assignReadOnly create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R assignReadOnly","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 400
[
  {
    "message": "P68 custom error",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused assignId activate
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### refused assignId create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R assignId","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 400
[
  {
    "message": "P68 custom error",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused assignUnknown activate
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### refused assignUnknown create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R assignUnknown","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 400
[
  {
    "message": "P68 custom error",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused assignRecordWhole activate
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### refused assignRecordWhole create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R assignRecordWhole","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 400
[
  {
    "message": "P68 custom error",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204


NOTE: the five entries after "refused customErrors create" (loops … assignRecordWhole) activated version 4 (customErrors) by mistake; they are repeated below against each new version.

### refused loops activate v5
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":5}}
HTTP/1.1 204

### refused loops create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R loops","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003dSV5AAM",
  "success": true,
  "errors": []
}

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused assignReadOnly activate v6
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":6}}
HTTP/1.1 204

### refused assignReadOnly create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R assignReadOnly","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 400
[
  {
    "message": "Invalid target field for field update.",
    "errorCode": "INVALID_FIELD_FOR_INSERT_UPDATE",
    "fields": [
      "ExpectedRevenue"
    ]
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused assignId activate v7
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":7}}
HTTP/1.1 204

### refused assignId create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R assignId","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 400
[
  {
    "message": "Invalid target field for field update.",
    "errorCode": "INVALID_FIELD_FOR_INSERT_UPDATE",
    "fields": [
      "Id"
    ]
  }
]

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused assignUnknown activate v8
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":8}}
HTTP/1.1 400
[
  {
    "message": "X (Assignment) - The element has an invalid reference to \"$Record.NoSuch__c\".",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": "$Record.NoSuch__c",
        "erroneousElementApiName": "X",
        "erroneousElementType": "Assignment",
        "erroneousFields": null,
        "extendedErrorCode": "ELEMENT_INVALID_REFERENCE",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### refused assignUnknown create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R assignUnknown","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003da0HAAQ",
  "success": true,
  "errors": []
}

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused assignRecordWhole activate v8
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":8}}
HTTP/1.1 204

### refused assignRecordWhole create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R assignRecordWhole","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003da3VAAQ",
  "success": true,
  "errors": []
}

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### refused recordUpdatesRecordSet activate v9
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":9}}
HTTP/1.1 204

### refused recordUpdatesRecordSet create
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 R recordUpdatesRecordSet","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003daDBAAY",
  "success": true,
  "errors": []
}

### refused recordUpdatesRecordSet read
GET /services/data/v66.0/sobjects/Opportunity/006i8000003daDBAAY?fields=Description,P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003daDBAAY"
  },
  "Description": "via-update",
  "P68Tag__c": "ABC",
  "Id": "006i8000003daDBAAY"
}

### activate P65_Obs4_QueryLoop v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### anchor account
POST /services/data/v66.0/sobjects/Account
{"Name":"P68 Anchor"}
HTTP/1.1 201
{
  "id": "001i800000E7vi2AAB",
  "success": true,
  "errors": []
}

### activate P65_Obs4_QueryLoop v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs1_BeforeSave v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### bulk create 200 (mode none)
POST /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "Name": "P68 Bulk 000", "StageName": "Prospecting", "CloseDate": "2027-01-31", "P68Mode__c": "none", "P65Loops__c": 0}, {"attributes": {"type": "Opportunity"}, "Name": "P68 Bulk 001", "StageName": "Prospecting", "CloseDate": "2027-01-31", "P68Mode__c": "none", "P65Loops__c": 0}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": true,
  "errors": []
}

### bulk update 200 mode=lookup loops=0 bad=none: allOrNone=false
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": true,
  "errors": []
}

### bulk update 200 mode=loop loops=60 bad=none: allOrNone=false
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "loop", "P65Loops__c": 60, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "loop", "P65Loops__c": 60, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": true,
  "errors": []
}

### bulk update 200 mode=loop loops=101 bad=none: allOrNone=false
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "loop", "P65Loops__c": 101, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "loop", "P65Loops__c": 101, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": false,
  "errors": [
    {
      "statusCode": "LIMIT_EXCEEDED",
      "message": "We can't save this record because the “P68 B” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 1003980462-572378 (824709315)",
      "fields": []
    }
  ]
}

### bulk update 200 mode=lookup loops=0 bad=5:101 allOrNone=false
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": true,
  "errors": []
}

### bulk update 200 mode=lookup loops=0 bad=5:101 allOrNone=true
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": true, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": true,
  "errors": []
}

### rest patch loop 101
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003daEnAAI
{"P68Mode__c":"loop","P65Loops__c":101}
HTTP/1.1 400
[
  {
    "message": "We can't save this record because the “P68 B” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 1922097032-220486 (824709315)",
    "errorCode": "LIMIT_EXCEEDED",
    "fields": []
  }
]

### rest patch loopfault 101
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003daEnAAI
{"P68Mode__c":"loopfault","P65Loops__c":101}
HTTP/1.1 204

### read after loopfault
GET /services/data/v66.0/sobjects/Opportunity/006i8000003daEnAAI?fields=P68Tag__c,P68Mode__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003daEnAAI"
  },
  "P68Tag__c": "BBLBBLBLBF:Too many SOQL queries: 101",
  "P68Mode__c": "loopfault",
  "Id": "006i8000003daEnAAI"
}

### bulk update 200 mode=lookup row 5 loop 101 allOrNone=false
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
199 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": false,
  "errors": [
    {
      "statusCode": "CANNOT_EXECUTE_FLOW_TRIGGER",
      "message": "We can't save this record because the “P68 B” process failed. Give your Salesforce admin these details. This interview has been terminated as another interview in the same bulk execution request failed with the following error: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 110792711-488034 (824709315)",
      "fields": []
    }
  ]
}
1 results like index 5 (indexes [5]):
{
  "id": "006i8000003daEsAAI",
  "success": false,
  "errors": [
    {
      "statusCode": "LIMIT_EXCEEDED",
      "message": "We can't save this record because the “P68 B” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 110792711-488034 (824709315)",
      "fields": []
    }
  ]
}

### bulk update 200 mode=lookup row 5 loop 101 allOrNone=true
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": true, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "lookup", "P65Loops__c": 0, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
199 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": false,
  "errors": [
    {
      "statusCode": "CANNOT_EXECUTE_FLOW_TRIGGER",
      "message": "We can't save this record because the “P68 B” process failed. Give your Salesforce admin these details. This interview has been terminated as another interview in the same bulk execution request failed with the following error: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 1476206689-427902 (824709315)",
      "fields": []
    }
  ]
}
1 results like index 5 (indexes [5]):
{
  "id": "006i8000003daEsAAI",
  "success": false,
  "errors": [
    {
      "statusCode": "LIMIT_EXCEEDED",
      "message": "We can't save this record because the “P68 B” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 1476206689-427902 (824709315)",
      "fields": []
    }
  ]
}

### activate P65_Obs2_OppStage v4
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### rest patch div by zero
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003daEoAAI
{"P68Mode__c":"div","P65Loops__c":0}
HTTP/1.1 204

### bulk update 200 row 5 div allOrNone=false
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "lookup", "P65Loops__c": 1, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "lookup", "P65Loops__c": 1, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": true,
  "errors": []
}

### activate P65_Obs2_OppStage v5
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":5}}
HTTP/1.1 204

### rest patch div by zero
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003daEoAAI
{"P68Mode__c":"div","P65Loops__c":0}
HTTP/1.1 204

### bulk update 200 row 5 div allOrNone=false
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "id": "006i8000003daEnAAI", "P68Mode__c": "lookup", "P65Loops__c": 1, "Description": "u"}, {"attributes": {"type": "Opportunity"}, "id": "006i8000003daEoAAI", "P68Mode__c": "lookup", "P65Loops__c": 1, "Description": "u"}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daEnAAI",
  "success": true,
  "errors": []
}

### bulk create 200 more (mode none)
POST /services/data/v66.0/composite/sobjects
{"allOrNone": false, "records": [{"attributes": {"type": "Opportunity"}, "Name": "P68 Bulk2 000", "StageName": "Prospecting", "CloseDate": "2027-01-31", "P68Mode__c": "none", "P65Loops__c": 0}, {"attributes": {"type": "Opportunity"}, "Name": "P68 Bulk2 001", "StageName": "Prospecting", "CloseDate": "2027-01-31", "P68Mode__c": "none", "P65Loops__c": 0}]}  … (200 records in all, built by scripts/bulk.py)
HTTP/1.1 200
200 results like index 0 (indexes [0, 1, 2, 3, 4]…):
{
  "id": "006i8000003daQ5AAI",
  "success": true,
  "errors": []
}

### activate P65_Obs1_BeforeSave v3
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":3}}
HTTP/1.1 204

### access create mode=access
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 Access","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"access"}
HTTP/1.1 201
{
  "id": "006i8000003daWXAAY",
  "success": true,
  "errors": []
}

### access read all fields
GET /services/data/v66.0/sobjects/Opportunity/006i8000003daWXAAY
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003daWXAAY"
  },
  "Id": "006i8000003daWXAAY",
  "IsDeleted": false,
  "AccountId": null,
  "Name": "P68 Access",
  "Description": null,
  "StageName": "Prospecting",
  "Amount": null,
  "Probability": 0,
  "CloseDate": "2027-01-31",
  "Type": null,
  "NextStep": null,
  "LeadSource": null,
  "IsClosed": false,
  "IsWon": false,
  "ForecastCategory": "Closed",
  "ForecastCategoryName": "Closed",
  "HasOpportunityLineItem": false,
  "Pricebook2Id": null,
  "OwnerId": "005i8000003LGCvAAO",
  "CreatedDate": "2026-12-17T22:30:50.000+0000",
  "CreatedById": "005i8000003LGCvAAO",
  "LastModifiedDate": "2026-12-17T22:30:50.000+0000",
  "LastModifiedById": "005i8000003LGCvAAO",
  "SystemModstamp": "2026-12-17T22:30:50.000+0000",
  "LastActivityDate": null,
  "PushCount": 0,
  "LastStageChangeDate": null,
  "FiscalQuarter": 1,
  "FiscalYear": 2027,
  "Fiscal": "2027 1",
  "ContactId": null,
  "LastViewedDate": "2026-12-17T22:30:50.000+0000",
  "LastReferencedDate": "2026-12-17T22:30:50.000+0000",
  "HasOpenActivity": false,
  "HasOverdueTask": false,
  "LastAmountChangedHistoryId": null,
  "LastCloseDateChangedHistoryId": null,
  "P65Count__c": null,
  "P65Loops__c": null,
  "P65Note__c": null,
  "P68Mode__c": "access",
  "P68ReadOnly__c": "ro",
  "P68Tag__c": "AB"
}

### access read hidden field explicitly
GET /services/data/v66.0/sobjects/Opportunity/006i8000003daWXAAY?fields=P68Hidden__c
HTTP/1.1 400
[
  {
    "message": "\nSELECT P68Hidden__c FROM Opportunity\n       ^\nERROR at Row:1:Column:8\nNo such column 'P68Hidden__c' on entity 'Opportunity'. If you are attempting to use a custom field, be sure to append the '__c' after the custom field name. Please reference your WSDL or the describe call for the appropriate names.",
    "errorCode": "INVALID_FIELD"
  }
]

### access query hidden field
GET /services/data/v66.0/query?q=SELECT+P68Hidden__c+FROM+Opportunity+WHERE+Id='006i8000003daWXAAY'
HTTP/1.1 400
[
  {
    "message": "\nSELECT P68Hidden__c FROM Opportunity WHERE\n       ^\nERROR at Row:1:Column:8\nNo such column 'P68Hidden__c' on entity 'Opportunity'. If you are attempting to use a custom field, be sure to append the '__c' after the custom field name. Please reference your WSDL or the describe call for the appropriate names.",
    "errorCode": "INVALID_FIELD"
  }
]

### access user sets read-only field
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003daWXAAY
{"P68ReadOnly__c":"user"}
HTTP/1.1 204

### access read after user PATCH of read-only field
GET /services/data/v66.0/sobjects/Opportunity/006i8000003daWXAAY?fields=P68ReadOnly__c,P68Tag__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003daWXAAY"
  },
  "P68ReadOnly__c": "ro",
  "P68Tag__c": "ABAB",
  "Id": "006i8000003daWXAAY"
}

### access read hidden field after granting read (temporary)
GET /services/data/v66.0/sobjects/Opportunity/006i8000003daWXAAY?fields=P68Hidden__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Opportunity",
    "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003daWXAAY"
  },
  "P68Hidden__c": "hid",
  "Id": "006i8000003daWXAAY"
}

### activate P67_Probe v4
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### master create P68 Master
POST /services/data/v66.0/sobjects/Account
{"Name":"P68 Master"}
HTTP/1.1 201
{
  "id": "001i800000E7x9sAAB",
  "success": true,
  "errors": []
}

### master read after create
GET /services/data/v66.0/sobjects/Account/001i800000E7x9sAAB?fields=Description,P65Total__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Account",
    "url": "/services/data/v66.0/sobjects/Account/001i800000E7x9sAAB"
  },
  "Description": "flow:0",
  "P65Total__c": 0,
  "Id": "001i800000E7x9sAAB"
}

### master: add detail amount 50
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P68 Detail","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000E7x9sAAB","Amount":50}
HTTP/1.1 201
{
  "id": "006i8000003daczAAA",
  "success": true,
  "errors": []
}

### master read after detail insert
GET /services/data/v66.0/sobjects/Account/001i800000E7x9sAAB?fields=Description,P65Total__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Account",
    "url": "/services/data/v66.0/sobjects/Account/001i800000E7x9sAAB"
  },
  "Description": "flow:50",
  "P65Total__c": 50,
  "Id": "001i800000E7x9sAAB"
}

### master own update
PATCH /services/data/v66.0/sobjects/Account/001i800000E7x9sAAB
{"Phone":"1"}
HTTP/1.1 204

### master read after own update
GET /services/data/v66.0/sobjects/Account/001i800000E7x9sAAB?fields=Description,P65Total__c
HTTP/1.1 200
{
  "attributes": {
    "type": "Account",
    "url": "/services/data/v66.0/sobjects/Account/001i800000E7x9sAAB"
  },
  "Description": "flow:50",
  "P65Total__c": 50,
  "Id": "001i800000E7x9sAAB"
}

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs1_BeforeSave v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs2_OppStage v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs4_QueryLoop v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs5_SelfUpdate v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

```
