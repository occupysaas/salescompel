### activate probe trig_create_nocond (P67_Probe v6)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":6}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe trig_every (P67_Probe v7)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":7}}
HTTP/1.1 400
[
  {
    "message": "This flow has a scheduled path with a time source based on when a record is created or updated. Configure the flow to run only when a record is updated to meet the condition requirements.",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": null,
        "erroneousElementApiName": "$Record",
        "erroneousElementType": "Start",
        "erroneousFields": null,
        "extendedErrorCode": "FLOW_SCHEDULED_PATH_REQUIRES_RECORD_CHANGED_TO_MEET_CRITERIA",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe field_every (P67_Probe v7)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":7}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs2_OppStage v9
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":9}}
HTTP/1.1 204

### create opp P70 O2a
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 O2a","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:02:47Z"}
HTTP/1.1 201
{
  "id": "006i8000003eFeXAAU",
  "success": true,
  "errors": []
}

### create opp P70 O3retime
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 O3retime","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:19:49Z"}
HTTP/1.1 201
{
  "id": "006i8000003eE9DAAU",
  "success": true,
  "errors": []
}

### activate probe trig_update_only (P67_Probe v8)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":8}}
HTTP/1.1 204

### O3retime update when
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003eE9DAAU
{"P70When__c":"2026-12-18T06:04:52Z"}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### create opp P70 O3cancel
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 O3cancel","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:04:54Z"}
HTTP/1.1 201
{
  "id": "006i8000003eD02AAE",
  "success": true,
  "errors": []
}

### O3cancel update mode
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003eD02AAE
{"P68Mode__c":"x"}
HTTP/1.1 204

### create opp P70 O3still
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 O3still","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:04:58Z"}
HTTP/1.1 201
{
  "id": "006i8000003eFhlAAE",
  "success": true,
  "errors": []
}

### O3still update amount
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003eFhlAAE
{"Amount":5}
HTTP/1.1 204

### activate probe trig_update_every (P67_Probe v9)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":9}}
HTTP/1.1 400
[
  {
    "message": "This flow has a scheduled path with a time source based on when a record is created or updated. Configure the flow to run only when a record is updated to meet the condition requirements.",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": null,
        "erroneousElementApiName": "$Record",
        "erroneousElementType": "Start",
        "erroneousFields": null,
        "extendedErrorCode": "FLOW_SCHEDULED_PATH_REQUIRES_RECORD_CHANGED_TO_MEET_CRITERIA",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### create opp P70 O3delete
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 O3delete","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:05:03Z"}
HTTP/1.1 201
{
  "id": "006i8000003eFoDAAU",
  "success": true,
  "errors": []
}

### O3delete
DELETE /services/data/v66.0/sobjects/Opportunity/006i8000003eFoDAAU


### create opp P70 O3empty
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 O3empty","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok"}
HTTP/1.1 201
{
  "id": "006i8000003eFppAAE",
  "success": true,
  "errors": []
}

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### O6 batch create
POST /services/data/v66.0/composite/sobjects
{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"P70 B1","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok"},{"attributes":{"type":"Opportunity"},"Name":"P70 B2","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"fail"},{"attributes":{"type":"Opportunity"},"Name":"P70 B3","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok"}]}
HTTP/1.1 200
[
  {
    "id": "006i8000003eFwHAAU",
    "success": true,
    "errors": []
  },
  {
    "id": "006i8000003eFwIAAU",
    "success": true,
    "errors": []
  },
  {
    "id": "006i8000003eFwJAAU",
    "success": true,
    "errors": []
  }
]

### create P70S1
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70S1","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003eGXNAA2",
  "success": true,
  "errors": []
}

### create P70S2
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70S2","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003eGYzAAM",
  "success": true,
  "errors": []
}

### create P70S3
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70S3","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003eGabAAE",
  "success": true,
  "errors": []
}

### activate probe unit_weeks (P67_Probe v9)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":9}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs4_QueryLoop v13
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":13}}
HTTP/1.1 204

### activate probe unit_hours (P67_Probe v10)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":10}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### queryAll P70 tasks
GET /services/data/v66.0/queryAll?q=SELECT%20Subject%2C%20CreatedDate%2C%20CreatedBy.Username%2C%20IsDeleted%20FROM%20Task%20WHERE%20Subject%20LIKE%20%27P70%7C%25%27%20ORDER%20BY%20CreatedDate
HTTP/1.1 200
{
  "totalSize": 9,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBiHEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFeXAAU|2026-12-18 05:59:49Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9qDEAQ"
      },
      "Subject": "P70|A1|v1|006i8000003eE9DAAU|2026-12-18 05:59:51Z|P70 O3retime|ok||2026-12-18 06:19:49Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:51.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBjtEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eD02AAE|2026-12-18 05:59:56Z|P70 O3cancel|ok||2026-12-18 06:04:54Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:56.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBlVEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFhlAAE|2026-12-18 06:00:00Z|P70 O3still|ok||2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oB0lEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFoDAAU|2026-12-18 06:00:04Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:05.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9i6EAA"
      },
      "Subject": "P70|A1|v1|006i8000003eFppAAE|2026-12-18 06:00:09Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:09.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBojEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwJAAU|2026-12-18 06:00:21Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBokEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwHAAU|2026-12-18 06:00:21Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBolEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwIAAU|2026-12-18 06:00:21Z|P70 B2|fail|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    }
  ]
}

### activate probe unit_days (P67_Probe v11)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":11}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe unit_months (P67_Probe v12)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":12}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe date_field_minutes (P67_Probe v13)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":13}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe trig_before (P67_Probe v14)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":14}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe field_before (P67_Probe v15)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":15}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe zero (P67_Probe v16)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":16}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe big (P67_Probe v17)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":17}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe batch_201 (P67_Probe v18)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":18}}
HTTP/1.1 400
[
  {
    "message": "P1 (Scheduled Path) - Enter a batch size between 1 and 200.",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "erroneousElementApiName": "P1",
        "erroneousElementType": "ScheduledPath",
        "erroneousFields": null,
        "extendedErrorCode": "FLOW_SCHEDULED_PATH_INVALID_BATCH_SIZE",
        "severity": "INFO"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe batch_0 (P67_Probe v18)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":18}}
HTTP/1.1 400
[
  {
    "message": "P1 (Scheduled Path) - Enter a batch size between 1 and 200.",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "erroneousElementApiName": "P1",
        "erroneousElementType": "ScheduledPath",
        "erroneousFields": null,
        "extendedErrorCode": "FLOW_SCHEDULED_PATH_INVALID_BATCH_SIZE",
        "severity": "INFO"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe batch_50 (P67_Probe v18)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":18}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe prior (P67_Probe v19)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":19}}
HTTP/1.1 400
[
  {
    "message": "PTask (Create Records) - Only flow paths that run immediately can reference the prior values of the triggering record. Remove the $Record__Prior reference from the \"PTask\" Create Records element in the \"P1\" scheduled path. ",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": "PTask",
        "elementType": "Create Records",
        "erroneousElementApiName": "PTask",
        "erroneousElementType": "RecordCreate",
        "erroneousFields": null,
        "extendedErrorCode": "FLOW_SCHEDULED_PATH_INCOMPATIBLE_WITH_RECORD_PRIOR",
        "pathName": "P1",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### queryAll P70 tasks
GET /services/data/v66.0/queryAll?q=SELECT%20Subject%2C%20CreatedDate%2C%20CreatedBy.Username%2C%20IsDeleted%20FROM%20Task%20WHERE%20Subject%20LIKE%20%27P70%7C%25%27%20ORDER%20BY%20CreatedDate
HTTP/1.1 200
{
  "totalSize": 18,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBiHEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFeXAAU|2026-12-18 05:59:49Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9qDEAQ"
      },
      "Subject": "P70|A1|v1|006i8000003eE9DAAU|2026-12-18 05:59:51Z|P70 O3retime|ok||2026-12-18 06:19:49Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:51.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBjtEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eD02AAE|2026-12-18 05:59:56Z|P70 O3cancel|ok||2026-12-18 06:04:54Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:56.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBlVEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFhlAAE|2026-12-18 06:00:00Z|P70 O3still|ok||2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oB0lEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFoDAAU|2026-12-18 06:00:04Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:05.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9i6EAA"
      },
      "Subject": "P70|A1|v1|006i8000003eFppAAE|2026-12-18 06:00:09Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:09.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBokEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwHAAU|2026-12-18 06:00:21Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBolEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwIAAU|2026-12-18 06:00:21Z|P70 B2|fail|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBojEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwJAAU|2026-12-18 06:00:21Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAaxEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eFeXAAU|2026-12-18 06:01:47Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAawEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eE9DAAU|2026-12-18 06:01:47Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IqEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwJAAU|2026-12-18 06:01:49Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IrEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFhlAAE|2026-12-18 06:01:49Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IsEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFppAAE|2026-12-18 06:01:49Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6ItEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFoDAAU|2026-12-18 06:01:49Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IuEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwHAAU|2026-12-18 06:01:49Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCHlEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFeXAAU|2026-12-18 06:03:55Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:03:55.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCMbEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eE9DAAU|2026-12-18 06:05:52Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:05:52.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    }
  ]
}

### create opp P70 O3delete2
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 O3delete2","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:10:06Z"}
HTTP/1.1 201
{
  "id": "006i8000003eCTmAAM",
  "success": true,
  "errors": []
}

### activate probe sched_Once (P67_Probe v19)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":19}}
HTTP/1.1 204

### O3delete2 006i8000003eCTmAAM deleted via sf data delete record at 06:07:15
### create opp P70 V1
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 V1","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:14:15Z"}
HTTP/1.1 201
{
  "id": "006i8000003eHRpAAM",
  "success": true,
  "errors": []
}

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P65_Obs2_OppStage v10
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":10}}
HTTP/1.1 204

### activate probe sched_Daily (P67_Probe v20)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":20}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe sched_Weekly (P67_Probe v21)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":21}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe sched_Monthly (P67_Probe v22)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":22}}
HTTP/1.1 400
[
  {
    "message": "When the TriggerType field is set to \"Scheduled\", the Frequency field can't be set to \"Monthly\".",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "erroneousElementApiName": "frequency",
        "erroneousElementType": "Start",
        "erroneousFields": null,
        "extendedErrorCode": "SETTING_FIELD_VALUE_MAKES_OTHER_FIELD_VALUE_UNSUPPORTED",
        "fieldName": "TriggerType",
        "fieldValue": "Scheduled",
        "otherFieldName": "Frequency",
        "otherFieldValue": "Monthly",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe sched_Hourly (P67_Probe v22)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":22}}
HTTP/1.1 400
[
  {
    "message": "When the TriggerType field is set to \"Scheduled\", the Frequency field can't be set to \"Hourly\".",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "erroneousElementApiName": "frequency",
        "erroneousElementType": "Start",
        "erroneousFields": null,
        "extendedErrorCode": "SETTING_FIELD_VALUE_MAKES_OTHER_FIELD_VALUE_UNSUPPORTED",
        "fieldName": "TriggerType",
        "fieldValue": "Scheduled",
        "otherFieldName": "Frequency",
        "otherFieldValue": "Hourly",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe sched_Daily_noobj (P67_Probe v22)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":22}}
HTTP/1.1 400
[
  {
    "message": "factsP (Formula) - The formula expression is invalid: Field $Record.Id does not exist. Check spelling.",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "erroneousElementApiName": "factsP",
        "erroneousElementType": "Formula",
        "erroneousFields": null,
        "extendedErrorCode": "FORMULA_EXPRESSION_INVALID",
        "formulaExpression": "LEFT(\"P70|P|sched_Daily_noobj|\" & {!$Record.Id} & \"|\" & TEXT({!$Flow.CurrentDateTime}) & \"|\" & {!$Record.Name} & \"|\" & {!$Record.Description} & \"|\" & TEXT({!$Record.Amount}) & \"|\" & TEXT({!$Record.P70When__c}) & \"|\" & {!$User.Username}, 255)",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  },
  {
    "message": "factsP (Formula) - The element has an invalid reference to \"$Record.Id\".",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": "$Record.Id",
        "erroneousElementApiName": "factsP",
        "erroneousElementType": "Formula",
        "erroneousFields": null,
        "extendedErrorCode": "ELEMENT_INVALID_REFERENCE",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  },
  {
    "message": "factsP (Formula) - The element has an invalid reference to \"$Record.Name\".",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": "$Record.Name",
        "erroneousElementApiName": "factsP",
        "erroneousElementType": "Formula",
        "erroneousFields": null,
        "extendedErrorCode": "ELEMENT_INVALID_REFERENCE",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  },
  {
    "message": "factsP (Formula) - The element has an invalid reference to \"$Record.Description\".",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": "$Record.Description",
        "erroneousElementApiName": "factsP",
        "erroneousElementType": "Formula",
        "erroneousFields": null,
        "extendedErrorCode": "ELEMENT_INVALID_REFERENCE",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  },
  {
    "message": "factsP (Formula) - The element has an invalid reference to \"$Record.Amount\".",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": "$Record.Amount",
        "erroneousElementApiName": "factsP",
        "erroneousElementType": "Formula",
        "erroneousFields": null,
        "extendedErrorCode": "ELEMENT_INVALID_REFERENCE",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  },
  {
    "message": "factsP (Formula) - The element has an invalid reference to \"$Record.P70When__c\".",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "elementName": "$Record.P70When__c",
        "erroneousElementApiName": "factsP",
        "erroneousElementType": "Formula",
        "erroneousFields": null,
        "extendedErrorCode": "ELEMENT_INVALID_REFERENCE",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe sched_Daily_formula (P67_Probe v22)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":22}}
HTTP/1.1 400
[
  {
    "message": "The formula expression is invalid.",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "erroneousElementApiName": "$Record",
        "erroneousElementType": "Start",
        "erroneousFields": null,
        "extendedErrorCode": "FORMULA_EXPRESSION_INVALID",
        "formulaExpression": "BEGINS({!$Record.Name}, 'P70R')",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### queryAll P70 tasks
GET /services/data/v66.0/queryAll?q=SELECT%20Subject%2C%20CreatedDate%2C%20CreatedBy.Username%2C%20IsDeleted%20FROM%20Task%20WHERE%20Subject%20LIKE%20%27P70%7C%25%27%20ORDER%20BY%20CreatedDate
HTTP/1.1 200
{
  "totalSize": 26,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBiHEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFeXAAU|2026-12-18 05:59:49Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9qDEAQ"
      },
      "Subject": "P70|A1|v1|006i8000003eE9DAAU|2026-12-18 05:59:51Z|P70 O3retime|ok||2026-12-18 06:19:49Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:51.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBjtEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eD02AAE|2026-12-18 05:59:56Z|P70 O3cancel|ok||2026-12-18 06:04:54Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:56.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBlVEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFhlAAE|2026-12-18 06:00:00Z|P70 O3still|ok||2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oB0lEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFoDAAU|2026-12-18 06:00:04Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:05.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9i6EAA"
      },
      "Subject": "P70|A1|v1|006i8000003eFppAAE|2026-12-18 06:00:09Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:09.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBolEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwIAAU|2026-12-18 06:00:21Z|P70 B2|fail|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBojEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwJAAU|2026-12-18 06:00:21Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBokEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwHAAU|2026-12-18 06:00:21Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAawEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eE9DAAU|2026-12-18 06:01:47Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAaxEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eFeXAAU|2026-12-18 06:01:47Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IqEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwJAAU|2026-12-18 06:01:49Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IrEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFhlAAE|2026-12-18 06:01:49Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IsEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFppAAE|2026-12-18 06:01:49Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6ItEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFoDAAU|2026-12-18 06:01:49Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IuEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwHAAU|2026-12-18 06:01:49Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCHlEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFeXAAU|2026-12-18 06:03:55Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:03:55.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCMbEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eE9DAAU|2026-12-18 06:05:52Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:05:52.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCT4EAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFhlAAE|2026-12-18 06:07:10Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCUfEAM"
      },
      "Subject": "P70|A1|v1|006i8000003eCTmAAM|2026-12-18 06:07:10Z|P70 O3delete2|ok||2026-12-18 06:10:06Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": true
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCT3EAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFoDAAU|2026-12-18 06:07:10Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCWHEA2"
      },
      "Subject": "P70|A1|v1|006i8000003eHRpAAM|2026-12-18 06:07:18Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:18.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBgiEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGXNAA2|2026-12-18 06:08:00Z|P70S1||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBghEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGYzAAM|2026-12-18 06:08:00Z|P70S2||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBggEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGabAAE|2026-12-18 06:08:00Z|P70S3||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCcjEAE"
      },
      "Subject": "P70|T1|v2|006i8000003eHRpAAM|2026-12-18 06:09:02Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:09:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    }
  ]
}

### activate probe formula_rt (P67_Probe v22)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":22}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe sched_Daily_noobj (P67_Probe v23)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":23}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate probe sched_Daily_formula (P67_Probe v24)
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":24}}
HTTP/1.1 400
[
  {
    "message": "The formula expression is invalid.",
    "errorCode": "FLOW_EXCEPTION",
    "fields": [],
    "extendedErrorDetails": [
      {
        "erroneousElementApiName": "$Record",
        "erroneousElementType": "Start",
        "erroneousFields": null,
        "extendedErrorCode": "FORMULA_EXPRESSION_INVALID",
        "formulaExpression": "BEGINS({!$Record.Name}, 'P70R')",
        "severity": "WARNING_BLOCK_ACTIVATION"
      }
    ]
  }
]

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### O3recur: O2a P70When moved to now+2m after F1 ran
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003eFeXAAU
{"P70When__c":"2026-12-18T06:14:26Z"}
HTTP/1.1 204

### create opp P70 Past
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 Past","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:02:30Z"}
HTTP/1.1 201
{
  "id": "006i8000003eHhyAAE",
  "success": true,
  "errors": []
}

### queryAll P70 tasks
GET /services/data/v66.0/queryAll?q=SELECT%20Subject%2C%20CreatedDate%2C%20CreatedBy.Username%2C%20IsDeleted%20FROM%20Task%20WHERE%20Subject%20LIKE%20%27P70%7C%25%27%20ORDER%20BY%20CreatedDate
HTTP/1.1 200
{
  "totalSize": 31,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBiHEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFeXAAU|2026-12-18 05:59:49Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9qDEAQ"
      },
      "Subject": "P70|A1|v1|006i8000003eE9DAAU|2026-12-18 05:59:51Z|P70 O3retime|ok||2026-12-18 06:19:49Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:51.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBjtEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eD02AAE|2026-12-18 05:59:56Z|P70 O3cancel|ok||2026-12-18 06:04:54Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:56.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBlVEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFhlAAE|2026-12-18 06:00:00Z|P70 O3still|ok||2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oB0lEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFoDAAU|2026-12-18 06:00:04Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:05.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9i6EAA"
      },
      "Subject": "P70|A1|v1|006i8000003eFppAAE|2026-12-18 06:00:09Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:09.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBolEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwIAAU|2026-12-18 06:00:21Z|P70 B2|fail|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBojEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwJAAU|2026-12-18 06:00:21Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBokEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwHAAU|2026-12-18 06:00:21Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAawEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eE9DAAU|2026-12-18 06:01:47Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAaxEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eFeXAAU|2026-12-18 06:01:47Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IqEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwJAAU|2026-12-18 06:01:49Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IrEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFhlAAE|2026-12-18 06:01:49Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IsEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFppAAE|2026-12-18 06:01:49Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6ItEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFoDAAU|2026-12-18 06:01:49Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IuEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwHAAU|2026-12-18 06:01:49Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCHlEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFeXAAU|2026-12-18 06:03:55Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:03:55.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCMbEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eE9DAAU|2026-12-18 06:05:52Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:05:52.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCT4EAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFhlAAE|2026-12-18 06:07:10Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCUfEAM"
      },
      "Subject": "P70|A1|v1|006i8000003eCTmAAM|2026-12-18 06:07:10Z|P70 O3delete2|ok||2026-12-18 06:10:06Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": true
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCT3EAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFoDAAU|2026-12-18 06:07:10Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCWHEA2"
      },
      "Subject": "P70|A1|v1|006i8000003eHRpAAM|2026-12-18 06:07:18Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:18.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBgiEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGXNAA2|2026-12-18 06:08:00Z|P70S1||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBghEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGYzAAM|2026-12-18 06:08:00Z|P70S2||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBggEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGabAAE|2026-12-18 06:08:00Z|P70S3||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCcjEAE"
      },
      "Subject": "P70|T1|v2|006i8000003eHRpAAM|2026-12-18 06:09:02Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:09:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCuTEAU"
      },
      "Subject": "P70|A1|v2|006i8000003eHhyAAE|2026-12-18 06:12:32Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:12:32.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCxhEAE"
      },
      "Subject": "P70|F1|v2|006i8000003eHhyAAE|2026-12-18 06:13:01Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:13:01.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD0vEAE"
      },
      "Subject": "P70|T1|v2|006i8000003eHhyAAE|2026-12-18 06:14:01Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:14:01.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD2YEAU"
      },
      "Subject": "P70|F1|v2|006i8000003eFeXAAU|2026-12-18 06:16:02Z|P70 O2a|ok||2026-12-18 06:14:26Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:16:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD2ZEAU"
      },
      "Subject": "P70|F1|v2|006i8000003eHRpAAM|2026-12-18 06:16:02Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:16:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    }
  ]
}

### query: SELECT Id, Name, P68Mode__c FROM Opportunity WHERE Name = 'P70 B2'
GET /services/data/v66.0/query?q=SELECT%20Id%2C%20Name%2C%20P68Mode__c%20FROM%20Opportunity%20WHERE%20Name%20%3D%20%27P70%20B2%27
HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003eFwIAAU"
      },
      "Id": "006i8000003eFwIAAU",
      "Name": "P70 B2",
      "P68Mode__c": "path"
    }
  ]
}

### create opp P70 X1
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P70 X1","StageName":"Prospecting","CloseDate":"2027-01-31","P68Mode__c":"path","Description":"ok","P70When__c":"2026-12-18T06:20:26Z"}
HTTP/1.1 201
{
  "id": "006i8000003eISjAAM",
  "success": true,
  "errors": []
}

### activate P65_Obs2_OppStage v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm3zAAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### queryAll P70 tasks
GET /services/data/v66.0/queryAll?q=SELECT%20Subject%2C%20CreatedDate%2C%20CreatedBy.Username%2C%20IsDeleted%20FROM%20Task%20WHERE%20Subject%20LIKE%20%27P70%7C%25%27%20ORDER%20BY%20CreatedDate
HTTP/1.1 200
{
  "totalSize": 32,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBiHEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFeXAAU|2026-12-18 05:59:49Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9qDEAQ"
      },
      "Subject": "P70|A1|v1|006i8000003eE9DAAU|2026-12-18 05:59:51Z|P70 O3retime|ok||2026-12-18 06:19:49Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:51.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBjtEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eD02AAE|2026-12-18 05:59:56Z|P70 O3cancel|ok||2026-12-18 06:04:54Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:56.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBlVEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFhlAAE|2026-12-18 06:00:00Z|P70 O3still|ok||2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oB0lEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFoDAAU|2026-12-18 06:00:04Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:05.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9i6EAA"
      },
      "Subject": "P70|A1|v1|006i8000003eFppAAE|2026-12-18 06:00:09Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:09.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBolEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwIAAU|2026-12-18 06:00:21Z|P70 B2|fail|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBojEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwJAAU|2026-12-18 06:00:21Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBokEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwHAAU|2026-12-18 06:00:21Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAawEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eE9DAAU|2026-12-18 06:01:47Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAaxEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eFeXAAU|2026-12-18 06:01:47Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IqEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwJAAU|2026-12-18 06:01:49Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IrEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFhlAAE|2026-12-18 06:01:49Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IsEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFppAAE|2026-12-18 06:01:49Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6ItEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFoDAAU|2026-12-18 06:01:49Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IuEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwHAAU|2026-12-18 06:01:49Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCHlEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFeXAAU|2026-12-18 06:03:55Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:03:55.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCMbEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eE9DAAU|2026-12-18 06:05:52Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:05:52.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCT4EAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFhlAAE|2026-12-18 06:07:10Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCUfEAM"
      },
      "Subject": "P70|A1|v1|006i8000003eCTmAAM|2026-12-18 06:07:10Z|P70 O3delete2|ok||2026-12-18 06:10:06Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": true
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCT3EAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFoDAAU|2026-12-18 06:07:10Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCWHEA2"
      },
      "Subject": "P70|A1|v1|006i8000003eHRpAAM|2026-12-18 06:07:18Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:18.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBgiEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGXNAA2|2026-12-18 06:08:00Z|P70S1||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBghEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGYzAAM|2026-12-18 06:08:00Z|P70S2||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBggEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGabAAE|2026-12-18 06:08:00Z|P70S3||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCcjEAE"
      },
      "Subject": "P70|T1|v2|006i8000003eHRpAAM|2026-12-18 06:09:02Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:09:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCuTEAU"
      },
      "Subject": "P70|A1|v2|006i8000003eHhyAAE|2026-12-18 06:12:32Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:12:32.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCxhEAE"
      },
      "Subject": "P70|F1|v2|006i8000003eHhyAAE|2026-12-18 06:13:01Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:13:01.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD0vEAE"
      },
      "Subject": "P70|T1|v2|006i8000003eHhyAAE|2026-12-18 06:14:01Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:14:01.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD2YEAU"
      },
      "Subject": "P70|F1|v2|006i8000003eFeXAAU|2026-12-18 06:16:02Z|P70 O2a|ok||2026-12-18 06:14:26Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:16:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD2ZEAU"
      },
      "Subject": "P70|F1|v2|006i8000003eHRpAAM|2026-12-18 06:16:02Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:16:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oED7EAM"
      },
      "Subject": "P70|A1|v2|006i8000003eISjAAM|2026-12-18 06:18:31Z|P70 X1|ok||2026-12-18 06:20:26Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:18:31.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    }
  ]
}

### queryAll P70 tasks
GET /services/data/v66.0/queryAll?q=SELECT%20Subject%2C%20CreatedDate%2C%20CreatedBy.Username%2C%20IsDeleted%20FROM%20Task%20WHERE%20Subject%20LIKE%20%27P70%7C%25%27%20ORDER%20BY%20CreatedDate
HTTP/1.1 200
{
  "totalSize": 32,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBiHEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFeXAAU|2026-12-18 05:59:49Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9qDEAQ"
      },
      "Subject": "P70|A1|v1|006i8000003eE9DAAU|2026-12-18 05:59:51Z|P70 O3retime|ok||2026-12-18 06:19:49Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:51.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBjtEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eD02AAE|2026-12-18 05:59:56Z|P70 O3cancel|ok||2026-12-18 06:04:54Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T05:59:56.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBlVEAU"
      },
      "Subject": "P70|A1|v1|006i8000003eFhlAAE|2026-12-18 06:00:00Z|P70 O3still|ok||2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oB0lEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFoDAAU|2026-12-18 06:00:04Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:05.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o9i6EAA"
      },
      "Subject": "P70|A1|v1|006i8000003eFppAAE|2026-12-18 06:00:09Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:09.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBolEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwIAAU|2026-12-18 06:00:21Z|P70 B2|fail|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBojEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwJAAU|2026-12-18 06:00:21Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBokEAE"
      },
      "Subject": "P70|A1|v1|006i8000003eFwHAAU|2026-12-18 06:00:21Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:00:21.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAawEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eE9DAAU|2026-12-18 06:01:47Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oAaxEAE"
      },
      "Subject": "P70|T1|v1|006i8000003eFeXAAU|2026-12-18 06:01:47Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:47.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IqEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwJAAU|2026-12-18 06:01:49Z|P70 B3|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IrEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFhlAAE|2026-12-18 06:01:49Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IsEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFppAAE|2026-12-18 06:01:49Z|P70 O3empty|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6ItEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFoDAAU|2026-12-18 06:01:49Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002o6IuEAI"
      },
      "Subject": "P70|T1|v1|006i8000003eFwHAAU|2026-12-18 06:01:49Z|P70 B1|ok|||thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:01:49.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCHlEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFeXAAU|2026-12-18 06:03:55Z|P70 O2a|ok||2026-12-18 06:02:47Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:03:55.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCMbEAM"
      },
      "Subject": "P70|F1|v1|006i8000003eE9DAAU|2026-12-18 06:05:52Z|P70 O3retime|ok||2026-12-18 06:04:52Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:05:52.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCT4EAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFhlAAE|2026-12-18 06:07:10Z|P70 O3still|ok|5|2026-12-18 06:04:58Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCUfEAM"
      },
      "Subject": "P70|A1|v1|006i8000003eCTmAAM|2026-12-18 06:07:10Z|P70 O3delete2|ok||2026-12-18 06:10:06Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": true
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCT3EAM"
      },
      "Subject": "P70|F1|v1|006i8000003eFoDAAU|2026-12-18 06:07:10Z|P70 O3delete|ok||2026-12-18 06:05:03Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:10.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCWHEA2"
      },
      "Subject": "P70|A1|v1|006i8000003eHRpAAM|2026-12-18 06:07:18Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:07:18.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBgiEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGXNAA2|2026-12-18 06:08:00Z|P70S1||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBghEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGYzAAM|2026-12-18 06:08:00Z|P70S2||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oBggEAE"
      },
      "Subject": "P70|S|Once|006i8000003eGabAAE|2026-12-18 06:08:00Z|P70S3||||autoproc@00di8000005gqoteaw",
      "CreatedDate": "2026-12-18T06:08:00.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGEXAA4"
        },
        "Username": "autoproc@00di8000005gqoteaw"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCcjEAE"
      },
      "Subject": "P70|T1|v2|006i8000003eHRpAAM|2026-12-18 06:09:02Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:09:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCuTEAU"
      },
      "Subject": "P70|A1|v2|006i8000003eHhyAAE|2026-12-18 06:12:32Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:12:32.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oCxhEAE"
      },
      "Subject": "P70|F1|v2|006i8000003eHhyAAE|2026-12-18 06:13:01Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:13:01.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD0vEAE"
      },
      "Subject": "P70|T1|v2|006i8000003eHhyAAE|2026-12-18 06:14:01Z|P70 Past|ok||2026-12-18 06:02:30Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:14:01.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD2YEAU"
      },
      "Subject": "P70|F1|v2|006i8000003eFeXAAU|2026-12-18 06:16:02Z|P70 O2a|ok||2026-12-18 06:14:26Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:16:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oD2ZEAU"
      },
      "Subject": "P70|F1|v2|006i8000003eHRpAAM|2026-12-18 06:16:02Z|P70 V1|ok||2026-12-18 06:14:15Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:16:02.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    },
    {
      "attributes": {
        "type": "Task",
        "url": "/services/data/v66.0/sobjects/Task/00Ti8000002oED7EAM"
      },
      "Subject": "P70|A1|v2|006i8000003eISjAAM|2026-12-18 06:18:31Z|P70 X1|ok||2026-12-18 06:20:26Z|thomas@meadowz.com",
      "CreatedDate": "2026-12-18T06:18:31.000+0000",
      "CreatedBy": {
        "attributes": {
          "type": "User",
          "url": "/services/data/v66.0/sobjects/User/005i8000003LGCvAAO"
        },
        "Username": "thomas@meadowz.com"
      },
      "IsDeleted": false
    }
  ]
}

### activate P65_Obs4_QueryLoop v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007dm40AAA
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

### activate P67_Probe v0
PATCH /services/data/v66.0/tooling/sobjects/FlowDefinition/300i8000007fgiPAAQ
{"Metadata":{"activeVersionNumber":0}}
HTTP/1.1 204

