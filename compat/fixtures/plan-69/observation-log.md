## Observation 2 and 3
### activate P65_Obs1_BeforeSave v4
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3yAAA
{"Metadata":{"activeVersionNumber":4}}
HTTP/1.1 204

### activate P65_Obs2_OppStage v6
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":6}}
HTTP/1.1 204

### create opp P69 O2 task (task)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O2 task","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"task","Amount":100}
HTTP/1.1 201
{
  "id": "006i8000003dstFAAQ",
  "success": true,
  "errors": []
}

### o2 update
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dstFAAQ
{"Amount":200}
HTTP/1.1 204

### query: SELECT Subject, CreatedDate FROM Task WHERE WhatId='006i8000003dstFAAQ' ORDER BY CreatedDate
GET /services/data/v66.0/query?q=SELECT%20Subject%2C%20CreatedDate%20FROM%20Task%20WHERE%20WhatId%3D%27006i8000003dstFAAQ%27%20ORDER%20BY%20CreatedDate
HTTP/1.1 200
{
  "totalSize": 2,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nvgjEAA"
      },
      "Subject": "P69|006i8000003dstFAAQ|2026-12-18 01:40:26Z|2026-12-18 01:40:26Z|b||",
      "CreatedDate": "2026-12-18T01:40:26.000+0000"
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nviLEAQ"
      },
      "Subject": "P69|006i8000003dstFAAQ|2026-12-18 01:40:26Z|2026-12-18 01:40:28Z|bb|100|006i8000003dstFAAQ",
      "CreatedDate": "2026-12-18T01:40:28.000+0000"
    }
  ]
}

### query: SELECT Id, CreatedDate, LastModifiedDate, P68Tag__c, Amount FROM Opportunity WHERE Id='006i8000003dstFAAQ'
GET /services/data/v66.0/query?q=SELECT%20Id%2C%20CreatedDate%2C%20LastModifiedDate%2C%20P68Tag__c%2C%20Amount%20FROM%20Opportunity%20WHERE%20Id%3D%27006i8000003dstFAAQ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dstFAAQ"
      },
      "Id": "006i8000003dstFAAQ",
      "CreatedDate": "2026-12-18T01:40:26.000+0000",
      "LastModifiedDate": "2026-12-18T01:40:28.000+0000",
      "P68Tag__c": "bb",
      "Amount": 200
    }
  ]
}

### create opp P69 O3 self (self)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O3 self","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"self","Amount":50}
HTTP/1.1 201
{
  "id": "006i8000003dswTAAQ",
  "success": true,
  "errors": []
}

### query: SELECT P68Tag__c, Amount FROM Opportunity WHERE Id='006i8000003dswTAAQ'
GET /services/data/v66.0/query?q=SELECT%20P68Tag__c%2C%20Amount%20FROM%20Opportunity%20WHERE%20Id%3D%27006i8000003dswTAAQ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dswTAAQ"
      },
      "P68Tag__c": "bS",
      "Amount": 60
    }
  ]
}

### o3 update
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003dswTAAQ
{"Description":"u"}
HTTP/1.1 204

### query: SELECT P68Tag__c, Amount FROM Opportunity WHERE Id='006i8000003dswTAAQ'
GET /services/data/v66.0/query?q=SELECT%20P68Tag__c%2C%20Amount%20FROM%20Opportunity%20WHERE%20Id%3D%27006i8000003dswTAAQ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dswTAAQ"
      },
      "P68Tag__c": "bSbS",
      "Amount": 70
    }
  ]
}

### create opp P69 O3 selfval (selfval)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O3 selfval","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"selfval","Amount":5}
HTTP/1.1 400
[
  {
    "message": "We can't save this record because the “P69 X” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: This error occurred when the flow tried to update records: FIELD_CUSTOM_VALIDATION_EXCEPTION: P65 rule saw the flow value. You can look up ExceptionCode values in the SOAP API Developer Guide.",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

## Observation 4
### activate P65_Obs5_SelfUpdate v7
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm41AAA
{"Metadata":{"activeVersionNumber":7}}
HTTP/1.1 204

### activate P67_Probe v5
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":5}}
HTTP/1.1 204

### o4 account
POST /services/data/v66.0/sobjects/Account
{"Name":"P69 Chain Acct","Description":"chain"}
HTTP/1.1 201
{
  "id": "001i800000E9bWYAAZ",
  "success": true,
  "errors": []
}

### query: SELECT Description FROM Account WHERE Id='001i800000E9bWYAAZ'
GET /services/data/v66.0/query?q=SELECT%20Description%20FROM%20Account%20WHERE%20Id%3D%27001i800000E9bWYAAZ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000E9bWYAAZ"
      },
      "Description": "chainB"
    }
  ]
}

### create opp P69 O4 chain (chain)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O4 chain","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"chain","Amount":10,"AccountId":"001i800000E9bWYAAZ"}
HTTP/1.1 201
{
  "id": "006i8000003dt2vAAA",
  "success": true,
  "errors": []
}

### query: SELECT Description FROM Account WHERE Id='001i800000E9bWYAAZ'
GET /services/data/v66.0/query?q=SELECT%20Description%20FROM%20Account%20WHERE%20Id%3D%27001i800000E9bWYAAZ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000E9bWYAAZ"
      },
      "Description": "chainBoBBo"
    }
  ]
}

### query: SELECT P68Tag__c FROM Opportunity WHERE AccountId='001i800000E9bWYAAZ'
GET /services/data/v66.0/query?q=SELECT%20P68Tag__c%20FROM%20Opportunity%20WHERE%20AccountId%3D%27001i800000E9bWYAAZ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dt2vAAA"
      },
      "P68Tag__c": "ab"
    }
  ]
}

### o4b account
POST /services/data/v66.0/sobjects/Account
{"Name":"P69 Chain Acct2","Description":"chain"}
HTTP/1.1 201
{
  "id": "001i800000E9WBvAAN",
  "success": true,
  "errors": []
}

### query: SELECT Description FROM Account WHERE Id='001i800000E9WBvAAN'
GET /services/data/v66.0/query?q=SELECT%20Description%20FROM%20Account%20WHERE%20Id%3D%27001i800000E9WBvAAN%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000E9WBvAAN"
      },
      "Description": "chainB"
    }
  ]
}

### create opp P69 O4b chain (chain)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O4b chain","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"chain","Amount":10,"AccountId":"001i800000E9WBvAAN"}
HTTP/1.1 201
{
  "id": "006i8000003dt69AAA",
  "success": true,
  "errors": []
}

### query: SELECT Description FROM Account WHERE Id='001i800000E9WBvAAN'
GET /services/data/v66.0/query?q=SELECT%20Description%20FROM%20Account%20WHERE%20Id%3D%27001i800000E9WBvAAN%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000E9WBvAAN"
      },
      "Description": "chainBoBBo"
    }
  ]
}

### query: SELECT P68Tag__c FROM Opportunity WHERE AccountId='001i800000E9WBvAAN'
GET /services/data/v66.0/query?q=SELECT%20P68Tag__c%20FROM%20Opportunity%20WHERE%20AccountId%3D%27001i800000E9WBvAAN%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dt69AAA"
      },
      "P68Tag__c": "ab"
    }
  ]
}

### o4c account
POST /services/data/v66.0/sobjects/Account
{"Name":"P69 Chain Acct3","Description":"chain"}
HTTP/1.1 201
{
  "id": "001i800000E9bgDAAR",
  "success": true,
  "errors": []
}

### create opp P69 O4c chain no amount (chain)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O4c chain no amount","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"chain","AccountId":"001i800000E9bgDAAR"}
HTTP/1.1 201
{
  "id": "006i8000003dt9NAAQ",
  "success": true,
  "errors": []
}

### query: SELECT Description, P65Total__c FROM Account WHERE Id='001i800000E9bgDAAR'
GET /services/data/v66.0/query?q=SELECT%20Description%2C%20P65Total__c%20FROM%20Account%20WHERE%20Id%3D%27001i800000E9bgDAAR%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000E9bgDAAR"
      },
      "Description": "chainBoB",
      "P65Total__c": 0
    }
  ]
}

### query: SELECT P68Tag__c FROM Opportunity WHERE AccountId='001i800000E9bgDAAR'
GET /services/data/v66.0/query?q=SELECT%20P68Tag__c%20FROM%20Opportunity%20WHERE%20AccountId%3D%27001i800000E9bgDAAR%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dt9NAAQ"
      },
      "P68Tag__c": "a"
    }
  ]
}

## Observation 5
### o5 collections create 200 mode task
Counter({(True, '[]'): 200})

### query: SELECT COUNT() FROM Task WHERE What.Name LIKE 'P69 O5 %'
GET /services/data/v66.0/query?q=SELECT%20COUNT%28%29%20FROM%20Task%20WHERE%20What.Name%20LIKE%20%27P69%20O5%20%25%27
HTTP/1.1 200
{
  "totalSize": 200,
  "done": true,
  "records": []
}

### o5 collections create 10 mode loop 100
Counter({(True, '[]'): 10})

### o5 collections create 10 mode loop 151
Counter({(False, '[{"statusCode": "LIMIT_EXCEEDED", "message": "We can\'t save this record because the \\u201cP69 X\\u201d process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 1003980462-700903 (824709315)", "fields": []}]'): 10})

### query: SELECT COUNT() FROM Task WHERE What.Name LIKE 'P69 O5B %'
GET /services/data/v66.0/query?q=SELECT%20COUNT%28%29%20FROM%20Task%20WHERE%20What.Name%20LIKE%20%27P69%20O5B%20%25%27
HTTP/1.1 200
{
  "totalSize": 400,
  "done": true,
  "records": []
}

## Observation 6
### create opp P69 O6 fail (fail)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O6 fail","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"fail","Amount":5}
HTTP/1.1 400
[
  {
    "message": "We can't save this record because the “P69 X” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the SOAP API Developer Guide.",
    "errorCode": "REQUIRED_FIELD_MISSING",
    "fields": []
  }
]

### create opp P69 O6 failfc (failfc)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O6 failfc","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"failfc","Amount":5}
HTTP/1.1 201
{
  "id": "006i8000003dtSjAAI",
  "success": true,
  "errors": []
}

### query: SELECT Subject FROM Task WHERE WhatId='006i8000003dtSjAAI'
GET /services/data/v66.0/query?q=SELECT%20Subject%20FROM%20Task%20WHERE%20WhatId%3D%27006i8000003dtSjAAI%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nwphEAA"
      },
      "Subject": "F:This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the <a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_a"
    }
  ]
}

### o6 collections task/fail/task
POST /services/data/v66.0/composite/sobjects
@/tmp/claude-1000/s/433341980053/scratchpad/c3.json
HTTP/1.1 200
[
  {
    "id": "006i8000003dtUOAAY",
    "success": true,
    "errors": []
  },
  {
    "success": false,
    "errors": [
      {
        "statusCode": "REQUIRED_FIELD_MISSING",
        "message": "We can't save this record because the “P69 X” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the SOAP API Developer Guide.",
        "fields": []
      }
    ]
  },
  {
    "id": "006i8000003dtUPAAY",
    "success": true,
    "errors": []
  }
]

### query: SELECT What.Name, Subject FROM Task WHERE What.Name LIKE 'P69 O6C %'
GET /services/data/v66.0/query?q=SELECT%20What.Name%2C%20Subject%20FROM%20Task%20WHERE%20What.Name%20LIKE%20%27P69%20O6C%20%25%27
HTTP/1.1 200
{
  "totalSize": 2,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nwrJEAQ"
      },
      "What": {
        "attributes": {
          "type": "Name",
          "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dtUOAAY"
        },
        "Name": "P69 O6C 0"
      },
      "Subject": "P69|006i8000003dtUOAAY|2026-12-18 01:43:28Z|2026-12-18 01:43:28Z|b||"
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nwrKEAQ"
      },
      "What": {
        "attributes": {
          "type": "Name",
          "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dtUPAAY"
        },
        "Name": "P69 O6C 2"
      },
      "Subject": "P69|006i8000003dtUPAAY|2026-12-18 01:43:28Z|2026-12-18 01:43:28Z|b||"
    }
  ]
}

### query: SELECT COUNT() FROM Contact WHERE FirstName='P69 no last'
GET /services/data/v66.0/query?q=SELECT%20COUNT%28%29%20FROM%20Contact%20WHERE%20FirstName%3D%27P69%20no%20last%27
HTTP/1.1 200
{
  "totalSize": 0,
  "done": true,
  "records": []
}

## Observation 7
### activate P65_Obs2_OppStage v7
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":7}}
HTTP/1.1 204

### activate P65_Obs4_QueryLoop v10
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":10}}
HTTP/1.1 204

### create opp P69 O7 order (order)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O7 order","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"order"}
HTTP/1.1 201
{
  "id": "006i8000003dtZBAAY",
  "success": true,
  "errors": []
}

### query: SELECT Id, Subject FROM Task WHERE WhatId='006i8000003dtZBAAY' ORDER BY Id
GET /services/data/v66.0/query?q=SELECT%20Id%2C%20Subject%20FROM%20Task%20WHERE%20WhatId%3D%27006i8000003dtZBAAY%27%20ORDER%20BY%20Id
HTTP/1.1 200
{
  "totalSize": 2,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nwsvEAA"
      },
      "Id": "00Ti8000002nwsvEAA",
      "Subject": "P69 order Y"
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nwswEAA"
      },
      "Id": "00Ti8000002nwswEAA",
      "Subject": "P69 order X"
    }
  ]
}

### activate P65_Obs2_OppStage v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs4_QueryLoop v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs2_OppStage v8
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":8}}
HTTP/1.1 204

### activate P65_Obs4_QueryLoop v10
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":10}}
HTTP/1.1 204

### create opp P69 O7b order (order)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O7b order","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"order"}
HTTP/1.1 201
{
  "id": "006i8000003dfUcAAI",
  "success": true,
  "errors": []
}

### query: SELECT Id, Subject FROM Task WHERE WhatId='006i8000003dfUcAAI' ORDER BY Id
GET /services/data/v66.0/query?q=SELECT%20Id%2C%20Subject%20FROM%20Task%20WHERE%20WhatId%3D%27006i8000003dfUcAAI%27%20ORDER%20BY%20Id
HTTP/1.1 200
{
  "totalSize": 2,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nww9EAA"
      },
      "Id": "00Ti8000002nww9EAA",
      "Subject": "P69 order X"
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002nwwAEAQ"
      },
      "Id": "00Ti8000002nwwAEAQ",
      "Subject": "P69 order Y"
    }
  ]
}

### activate P65_Obs4_QueryLoop v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

## Observation 8
### o8 account
POST /services/data/v66.0/sobjects/Account
{"Name":"P69 Rollup Acct"}
HTTP/1.1 201
{
  "id": "001i800000E9TlvAAF",
  "success": true,
  "errors": []
}

### create opp P69 O8 self (self)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O8 self","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"self","Amount":50,"AccountId":"001i800000E9TlvAAF"}
HTTP/1.1 201
{
  "id": "006i8000003dthFAAQ",
  "success": true,
  "errors": []
}

### query: SELECT Amount, P68Tag__c FROM Opportunity WHERE Id='006i8000003dthFAAQ'
GET /services/data/v66.0/query?q=SELECT%20Amount%2C%20P68Tag__c%20FROM%20Opportunity%20WHERE%20Id%3D%27006i8000003dthFAAQ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dthFAAQ"
      },
      "Amount": 60,
      "P68Tag__c": "bS"
    }
  ]
}

### query: SELECT P65Total__c, Description FROM Account WHERE Id='001i800000E9TlvAAF'
GET /services/data/v66.0/query?q=SELECT%20P65Total__c%2C%20Description%20FROM%20Account%20WHERE%20Id%3D%27001i800000E9TlvAAF%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000E9TlvAAF"
      },
      "P65Total__c": 60,
      "Description": "BB"
    }
  ]
}

## Observation 1
### o1 check-only deploy assign_name
{"status":0,"errs":[]}

### o1 check-only deploy assign_prior
{"status":1,"errs":["X (Assignment) - You can’t assign values to this read-only variable: $Record__Prior."]}

### o1 check-only deploy update_nofields
{"status":0,"errs":[]}

### o1 check-only deploy scheduled
{"status":0,"errs":[]}

### o1 check-only deploy custom_error
{"status":0,"errs":[]}

### activate P65_Obs4_QueryLoop v11
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":11}}
HTTP/1.1 204

### create opp P69 O1 assign (none)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O1 assign","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"none"}
HTTP/1.1 201
{
  "id": "006i8000003dthGAAQ",
  "success": true,
  "errors": []
}

### query: SELECT Name FROM Opportunity WHERE Id='006i8000003dthGAAQ'
GET /services/data/v66.0/query?q=SELECT%20Name%20FROM%20Opportunity%20WHERE%20Id%3D%27006i8000003dthGAAQ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003dthGAAQ"
      },
      "Name": "P69 O1 assign"
    }
  ]
}

### activate P65_Obs4_QueryLoop v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs4_QueryLoop v12
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":12}}
HTTP/1.1 204

### create opp P69 O1 assignupd (none)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P69 O1 assignupd","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"none"}
HTTP/1.1 201
{
  "id": "006i8000003di4IAAQ",
  "success": true,
  "errors": []
}

### query: SELECT Description, P68Tag__c FROM Opportunity WHERE Id='006i8000003di4IAAQ'
GET /services/data/v66.0/query?q=SELECT%20Description%2C%20P68Tag__c%20FROM%20Opportunity%20WHERE%20Id%3D%27006i8000003di4IAAQ%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003di4IAAQ"
      },
      "Description": "set by assignment",
      "P68Tag__c": "b"
    }
  ]
}

### activate P65_Obs4_QueryLoop v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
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

