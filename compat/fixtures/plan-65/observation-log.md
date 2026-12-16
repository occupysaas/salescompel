# Plan 65 observation log

Requests and responses from the reference trial org, 2026-12-16, API 66.0, in
the order they ran. Each entry is a label, the method and path, the request
body, the status line and the response body. The first two creates (run while
the flows were still drafts) and the Bulk CSV uploads and status polls are not
in the log; the Bulk results are summarized in the record (observation 6).

```text
### obs1+2 readback
GET /services/data/v66.0/query?q=SELECT+Id,Name,StageName,Probability,P65Note__c+FROM+Opportunity+WHERE+Name+LIKE+'P65%25'

HTTP/1.1 200
{
  "totalSize": 2,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003a6BgAAI"
      },
      "Id": "006i8000003a6BgAAI",
      "Name": "P65 obs1",
      "StageName": "Prospecting",
      "Probability": 0,
      "P65Note__c": "obs1"
    },
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFObAAM"
      },
      "Id": "006i8000003aFObAAM",
      "Name": "P65OBS2 a",
      "StageName": "Prospecting",
      "Probability": 0,
      "P65Note__c": null
    }
  ]
}

### obs1+2 readback
GET /services/data/v66.0/query?q=SELECT+Id,Name,StageName,Probability,P65Note__c+FROM+Opportunity+WHERE+Name+LIKE+'P65%25'

HTTP/1.1 200
{
  "totalSize": 2,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003a6BgAAI"
      },
      "Id": "006i8000003a6BgAAI",
      "Name": "P65 obs1",
      "StageName": "Prospecting",
      "Probability": 0,
      "P65Note__c": "obs1"
    },
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFObAAM"
      },
      "Id": "006i8000003aFObAAM",
      "Name": "P65OBS2 a",
      "StageName": "Prospecting",
      "Probability": 0,
      "P65Note__c": null
    }
  ]
}

### obs1 create opp note=obs1 (flow active)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 obs1 b","StageName":"Prospecting","CloseDate":"2027-01-31","P65Note__c":"obs1"}
HTTP/1.1 400
[
  {
    "message": "P65 rule saw the flow value",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### obs2 create opp P65OBS2 stage Prospecting (flow active)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65OBS2 b","StageName":"Prospecting","CloseDate":"2027-01-31"}
HTTP/1.1 201
{
  "id": "006i8000003aFWfAAM",
  "success": true,
  "errors": []
}

### obs5 create opp note=self
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 obs5","StageName":"Prospecting","CloseDate":"2027-01-31","P65Note__c":"self"}
HTTP/1.1 201
{
  "id": "006i8000003aFYHAA2",
  "success": true,
  "errors": []
}

### obs1/2/5 readback
GET /services/data/v66.0/query?q=SELECT+Name,StageName,Probability,P65Note__c,P65Count__c+FROM+Opportunity+WHERE+Name+LIKE+'P65%25'+ORDER+BY+CreatedDate

HTTP/1.1 200
{
  "totalSize": 4,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003a6BgAAI"
      },
      "Name": "P65 obs1",
      "StageName": "Prospecting",
      "Probability": 0,
      "P65Note__c": "obs1",
      "P65Count__c": null
    },
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFObAAM"
      },
      "Name": "P65OBS2 a",
      "StageName": "Prospecting",
      "Probability": 0,
      "P65Note__c": null,
      "P65Count__c": null
    },
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFWfAAM"
      },
      "Name": "P65OBS2 b",
      "StageName": "Closed Won",
      "Probability": 100,
      "P65Note__c": null,
      "P65Count__c": null
    },
    {
      "attributes": {
        "type": "Opportunity",
        "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFYHAA2"
      },
      "Name": "P65 obs5",
      "StageName": "Prospecting",
      "Probability": 0,
      "P65Note__c": "self",
      "P65Count__c": 1
    }
  ]
}

### stage picklist probabilities
GET /services/data/v66.0/query?q=SELECT+ApiName,DefaultProbability+FROM+OpportunityStage

HTTP/1.1 200
{
  "totalSize": 15,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa2EAG"
      },
      "ApiName": "Closed Lost",
      "DefaultProbability": 0
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBaAEAW"
      },
      "ApiName": "Closed Won",
      "DefaultProbability": 100
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBtBEAW"
      },
      "ApiName": "Qualify",
      "DefaultProbability": 10
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBtCEAW"
      },
      "ApiName": "Meet & Present",
      "DefaultProbability": 25
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBtDEAW"
      },
      "ApiName": "Propose",
      "DefaultProbability": 50
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBtEEAW"
      },
      "ApiName": "Negotiate",
      "DefaultProbability": 75
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa1EAG"
      },
      "ApiName": "Prospecting",
      "DefaultProbability": null
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa3EAG"
      },
      "ApiName": "Qualification",
      "DefaultProbability": null
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa4EAG"
      },
      "ApiName": "Needs Analysis",
      "DefaultProbability": null
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa5EAG"
      },
      "ApiName": "Value Proposition",
      "DefaultProbability": null
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa6EAG"
      },
      "ApiName": "Id. Decision Makers",
      "DefaultProbability": null
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa7EAG"
      },
      "ApiName": "Perception Analysis",
      "DefaultProbability": null
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa8EAG"
      },
      "ApiName": "Proposal/Price Quote",
      "DefaultProbability": null
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007GBa9EAG"
      },
      "ApiName": "Negotiation/Review",
      "DefaultProbability": null
    },
    {
      "attributes": {
        "type": "OpportunityStage",
        "url": "/services/data/v66.0/sobjects/OpportunityStage/01Ji8000007VbIbEAK"
      },
      "ApiName": "No Such Stage",
      "DefaultProbability": null
    }
  ]
}

### create account P65 A3a
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 A3a"}
HTTP/1.1 201
{
  "id": "001i800000DvZKwAAN",
  "success": true,
  "errors": []
}

### obs3a single opp amount 150 over cap
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 3a","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvZKwAAN","Amount":150}
HTTP/1.1 400
[
  {
    "message": "P65 master total over 100",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### create account P65 A3c
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 A3c"}
HTTP/1.1 201
{
  "id": "001i800000DvlsMAAR",
  "success": true,
  "errors": []
}

### obs3c collections allOrNone=false three opps 40/40/40 same master
POST /services/data/v66.0/composite/sobjects
{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"P65 3c-1","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvlsMAAR","Amount":40},{"attributes":{"type":"Opportunity"},"Name":"P65 3c-2","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvlsMAAR","Amount":40},{"attributes":{"type":"Opportunity"},"Name":"P65 3c-3","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvlsMAAR","Amount":40}]}
HTTP/1.1 200
[
  {
    "success": false,
    "errors": [
      {
        "statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
        "message": "P65 master total over 100",
        "fields": []
      }
    ]
  },
  {
    "success": false,
    "errors": [
      {
        "statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
        "message": "P65 master total over 100",
        "fields": []
      }
    ]
  },
  {
    "success": false,
    "errors": [
      {
        "statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
        "message": "P65 master total over 100",
        "fields": []
      }
    ]
  }
]

### obs3c readback
GET /services/data/v66.0/query?q=SELECT+Name,P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000DvlsMAAR'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DvlsMAAR"
      },
      "Name": "P65 A3c",
      "P65Total__c": 0,
      "Opportunities": null
    }
  ]
}

### create account P65 A7a
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 A7a"}
HTTP/1.1 201
{
  "id": "001i800000DvsvRAAR",
  "success": true,
  "errors": []
}

### create account P65 A7b
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 A7b"}
HTTP/1.1 201
{
  "id": "001i800000Dvsx3AAB",
  "success": true,
  "errors": []
}

### obs7 collections allOrNone=false A(M4,40) B(M4,70) C(M5,10)
POST /services/data/v66.0/composite/sobjects
{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"P65 7-A","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvsvRAAR","Amount":40},{"attributes":{"type":"Opportunity"},"Name":"P65 7-B","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvsvRAAR","Amount":70},{"attributes":{"type":"Opportunity"},"Name":"P65 7-C","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000Dvsx3AAB","Amount":10}]}
HTTP/1.1 200
[
  {
    "success": false,
    "errors": [
      {
        "statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
        "message": "P65 master total over 100",
        "fields": []
      }
    ]
  },
  {
    "success": false,
    "errors": [
      {
        "statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
        "message": "P65 master total over 100",
        "fields": []
      }
    ]
  },
  {
    "id": "006i8000003aFemAAE",
    "success": true,
    "errors": []
  }
]

### obs7 readback
GET /services/data/v66.0/query?q=SELECT+Name,P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id+IN+('001i800000DvsvRAAR','001i800000Dvsx3AAB')

HTTP/1.1 200
{
  "totalSize": 2,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DvsvRAAR"
      },
      "Name": "P65 A7a",
      "P65Total__c": 0,
      "Opportunities": null
    },
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvsx3AAB"
      },
      "Name": "P65 A7b",
      "P65Total__c": 10,
      "Opportunities": {
        "totalSize": 1,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFemAAE"
            },
            "Name": "P65 7-C",
            "Amount": 10
          }
        ]
      }
    }
  ]
}

### create account P65 A7c
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 A7c"}
HTTP/1.1 201
{
  "id": "001i800000DvsyfAAB",
  "success": true,
  "errors": []
}

### obs7b collections allOrNone=false A(M6,40) B(M6,120)
POST /services/data/v66.0/composite/sobjects
{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"P65 7b-A","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvsyfAAB","Amount":40},{"attributes":{"type":"Opportunity"},"Name":"P65 7b-B","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvsyfAAB","Amount":120}]}
HTTP/1.1 200
[
  {
    "success": false,
    "errors": [
      {
        "statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
        "message": "P65 master total over 100",
        "fields": []
      }
    ]
  },
  {
    "success": false,
    "errors": [
      {
        "statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
        "message": "P65 master total over 100",
        "fields": []
      }
    ]
  }
]

### obs7b readback
GET /services/data/v66.0/query?q=SELECT+Name,P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000DvsyfAAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DvsyfAAB"
      },
      "Name": "P65 A7c",
      "P65Total__c": 0,
      "Opportunities": null
    }
  ]
}

### create account P65 A3e
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 A3e"}
HTTP/1.1 201
{
  "id": "001i800000Dvt57AAB",
  "success": true,
  "errors": []
}

### create opp P65 3e-X
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 3e-X","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000Dvt57AAB","Amount":60}
HTTP/1.1 201
{
  "id": "006i8000003aFjZAAU",
  "success": true,
  "errors": []
}

### create opp P65 3e-Y
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 3e-Y","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000Dvt57AAB","Amount":30}
HTTP/1.1 201
{
  "id": "006i8000003aFV4AAM",
  "success": true,
  "errors": []
}

### readback 001i800000Dvt57AAB
GET /services/data/v66.0/query?q=SELECT+Name,P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000Dvt57AAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
      },
      "Name": "P65 A3e",
      "P65Total__c": 90,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM"
            },
            "Name": "P65 3e-Y",
            "Amount": 30
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU"
            },
            "Name": "P65 3e-X",
            "Amount": 60
          }
        ]
      }
    }
  ]
}

### obs3e collections PATCH allOrNone=true X 60->100, Y 30->0 (final 100, in-between 130)
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone":true,"records":[{"attributes":{"type":"Opportunity"},"id":"006i8000003aFjZAAU","Amount":100},{"attributes":{"type":"Opportunity"},"id":"006i8000003aFV4AAM","Amount":0}]}
HTTP/1.1 200
[
  {
    "id": "006i8000003aFjZAAU",
    "success": true,
    "errors": []
  },
  {
    "id": "006i8000003aFV4AAM",
    "success": true,
    "errors": []
  }
]

### readback 001i800000Dvt57AAB
GET /services/data/v66.0/query?q=SELECT+Name,P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000Dvt57AAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
      },
      "Name": "P65 A3e",
      "P65Total__c": 100,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM"
            },
            "Name": "P65 3e-Y",
            "Amount": 0
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU"
            },
            "Name": "P65 3e-X",
            "Amount": 100
          }
        ]
      }
    }
  ]
}

### reset
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone":true,"records":[{"attributes":{"type":"Opportunity"},"id":"006i8000003aFjZAAU","Amount":60},{"attributes":{"type":"Opportunity"},"id":"006i8000003aFV4AAM","Amount":30}]}
HTTP/1.1 200
[
  {
    "id": "006i8000003aFjZAAU",
    "success": true,
    "errors": []
  },
  {
    "id": "006i8000003aFV4AAM",
    "success": true,
    "errors": []
  }
]

### obs3e composite allOrNone=true two subrequests X->100 then Y->0
POST /services/data/v66.0/composite
{"allOrNone":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Amount":100}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":0}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "x"
    },
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "y"
    }
  ]
}

### readback 001i800000Dvt57AAB
GET /services/data/v66.0/query?q=SELECT+Name,P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000Dvt57AAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
      },
      "Name": "P65 A3e",
      "P65Total__c": 100,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM"
            },
            "Name": "P65 3e-Y",
            "Amount": 0
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU"
            },
            "Name": "P65 3e-X",
            "Amount": 100
          }
        ]
      }
    }
  ]
}

### obs3e control: single PATCH Y 0->30 (total 130)
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM
{"Amount":30}
HTTP/1.1 400
[
  {
    "message": "P65 master total over 100",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### obs3e composite allOrNone=false X->90 then Y->40 (in-between 130? X=100->90 total 90, Y 0->40 total 130 final)
POST /services/data/v66.0/composite
{"allOrNone":false,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":30}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y2","body":{"Amount":0}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": [
        {
          "message": "P65 master total over 100",
          "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
          "fields": []
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "y"
    },
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "y2"
    }
  ]
}

### create account P65 A3b
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 A3b"}
HTTP/1.1 201
{
  "id": "001i800000DvtDBAAZ",
  "success": true,
  "errors": []
}

### create opp P65 3b-P (rule inactive)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 3b-P","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvtDBAAZ","Amount":80}
HTTP/1.1 201
{
  "id": "006i8000003aFurAAE",
  "success": true,
  "errors": []
}

### create opp P65 3b-Q (rule inactive)
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 3b-Q","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvtDBAAZ","Amount":70}
HTTP/1.1 201
{
  "id": "006i8000003aDORAA2",
  "success": true,
  "errors": []
}

### obs3b detail update, roll-up unchanged (Name only), master at 150 over cap
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003aFurAAE
{"Name":"P65 3b-P renamed"}
HTTP/1.1 204


### obs3b detail update, roll-up changes 150->140 still over cap
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003aDORAA2
{"Amount":60}
HTTP/1.1 400
[
  {
    "message": "P65 master total over 100",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### obs3b detail update, roll-up changes 150->160
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003aDORAA2
{"Amount":80}
HTTP/1.1 400
[
  {
    "message": "P65 master total over 100",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### obs3b control: update master itself
PATCH /services/data/v66.0/sobjects/Account/001i800000DvtDBAAZ
{"Description":"x"}
HTTP/1.1 400
[
  {
    "message": "P65 master total over 100",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": []
  }
]

### obs3b readback
GET /services/data/v66.0/query?q=SELECT+Name,P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000DvtDBAAZ'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DvtDBAAZ"
      },
      "Name": "P65 A3b",
      "P65Total__c": 150,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aDORAA2"
            },
            "Name": "P65 3b-Q",
            "Amount": 70
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFurAAE"
            },
            "Name": "P65 3b-P renamed",
            "Amount": 80
          }
        ]
      }
    }
  ]
}

### create account P65 Obs4
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 Obs4"}
HTTP/1.1 201
{
  "id": "001i800000DvVytAAF",
  "success": true,
  "errors": []
}

### obs4 REST create loops=100
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 4-100","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":100}
HTTP/1.1 201
{
  "id": "006i8000003aFwTAAU",
  "success": true,
  "errors": []
}

### obs4 REST create loops=101
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 4-101","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":101}
HTTP/1.1 400
[
  {
    "message": "We can't save this record because the “P65 Obs4 Query Loop” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 642740431-120700 (824709315)",
    "errorCode": "LIMIT_EXCEEDED",
    "fields": []
  }
]

### obs4 collections allOrNone=false [loops=101, loops=0]
POST /services/data/v66.0/composite/sobjects
{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"P65 4c-101","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":101},{"attributes":{"type":"Opportunity"},"Name":"P65 4c-0","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":0}]}
HTTP/1.1 200
[
  {
    "success": false,
    "errors": [
      {
        "statusCode": "LIMIT_EXCEEDED",
        "message": "We can't save this record because the “P65 Obs4 Query Loop” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 1326096704-197482 (824709315)",
        "fields": []
      }
    ]
  },
  {
    "id": "006i8000003aFzjAAE",
    "success": true,
    "errors": []
  }
]

### obs4b collections allOrNone=false 3 rows loops=60 each (bulkified=60, per-row=180)
POST /services/data/v66.0/composite/sobjects
{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"P65 4b-1","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":60},{"attributes":{"type":"Opportunity"},"Name":"P65 4b-2","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":60},{"attributes":{"type":"Opportunity"},"Name":"P65 4b-3","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":60}]}
HTTP/1.1 200
[
  {
    "id": "006i8000003aG69AAE",
    "success": true,
    "errors": []
  },
  {
    "id": "006i8000003aG6AAAU",
    "success": true,
    "errors": []
  },
  {
    "id": "006i8000003aG6BAAU",
    "success": true,
    "errors": []
  }
]

### obs4c collections allOrNone=true [loops=101, loops=0]
POST /services/data/v66.0/composite/sobjects
{"allOrNone":true,"records":[{"attributes":{"type":"Opportunity"},"Name":"P65 4d-101","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":101},{"attributes":{"type":"Opportunity"},"Name":"P65 4d-0","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":0}]}
HTTP/1.1 200
[
  {
    "success": false,
    "errors": [
      {
        "statusCode": "LIMIT_EXCEEDED",
        "message": "We can't save this record because the “P65 Obs4 Query Loop” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 1681630592-185782 (824709315)",
        "fields": []
      }
    ]
  },
  {
    "success": false,
    "errors": [
      {
        "statusCode": "ALL_OR_NONE_OPERATION_ROLLED_BACK",
        "message": "Record rolled back because not all records were valid and the request was using AllOrNone header",
        "fields": []
      }
    ]
  }
]

### obs4d collections allOrNone=false [loops=0, loops=101, loops=0]
POST /services/data/v66.0/composite/sobjects
{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"P65 4e-a","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":0},{"attributes":{"type":"Opportunity"},"Name":"P65 4e-101","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":101},{"attributes":{"type":"Opportunity"},"Name":"P65 4e-b","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":0}]}
HTTP/1.1 200
[
  {
    "id": "006i8000003aG7oAAE",
    "success": true,
    "errors": []
  },
  {
    "success": false,
    "errors": [
      {
        "statusCode": "LIMIT_EXCEEDED",
        "message": "We can't save this record because the “P65 Obs4 Query Loop” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 2100788918-112734 (824709315)",
        "fields": []
      }
    ]
  },
  {
    "id": "006i8000003aG7pAAE",
    "success": true,
    "errors": []
  }
]

### obs6 create bulk job
POST /services/data/v66.0/jobs/ingest
{"object":"Opportunity","operation":"insert","contentType":"CSV","lineEnding":"LF"}
HTTP/1.1 200
{
  "id": "750i8000006B06ZAAS",
  "operation": "insert",
  "object": "Opportunity",
  "createdById": "005i8000003LGCvAAO",
  "createdDate": "2026-12-16T15:20:45.000+0000",
  "systemModstamp": "2026-12-16T15:20:45.000+0000",
  "state": "Open",
  "concurrencyMode": "Parallel",
  "contentType": "CSV",
  "apiVersion": 66,
  "contentUrl": "services/data/v66.0/jobs/ingest/750i8000006B06ZAAS/batches",
  "lineEnding": "LF",
  "columnDelimiter": "COMMA"
}

### obs6 close job
PATCH /services/data/v66.0/jobs/ingest/750i8000006B06ZAAS
{"state":"UploadComplete"}
HTTP/1.1 200
{
  "id": "750i8000006B06ZAAS",
  "operation": "insert",
  "object": "Opportunity",
  "createdById": "005i8000003LGCvAAO",
  "createdDate": "2026-12-16T15:20:45.000+0000",
  "systemModstamp": "2026-12-16T15:20:45.000+0000",
  "state": "UploadComplete",
  "concurrencyMode": "Parallel",
  "contentType": "CSV",
  "apiVersion": 66
}

### obs6 job info
GET /services/data/v66.0/jobs/ingest/750i8000006B06ZAAS

HTTP/1.1 200
{
  "id": "750i8000006B06ZAAS",
  "operation": "insert",
  "object": "Opportunity",
  "createdById": "005i8000003LGCvAAO",
  "createdDate": "2026-12-16T15:20:45.000+0000",
  "systemModstamp": "2026-12-16T15:20:55.000+0000",
  "state": "JobComplete",
  "concurrencyMode": "Parallel",
  "contentType": "CSV",
  "apiVersion": 66,
  "jobType": "V2Ingest",
  "lineEnding": "LF",
  "columnDelimiter": "COMMA",
  "numberRecordsProcessed": 400,
  "numberRecordsFailed": 0,
  "retries": 0,
  "totalProcessingTime": 3752,
  "apiActiveProcessingTime": 3474,
  "apexProcessingTime": 2751,
  "isPkChunkingSupported": false
}

### create account P65 Obs6b
POST /services/data/v66.0/sobjects/Account
{"Name":"P65 Obs6b"}
HTTP/1.1 201
{
  "id": "001i800000DvtmfAAB",
  "success": true,
  "errors": []
}

### obs6b create bulk job
POST /services/data/v66.0/jobs/ingest
{"object":"Opportunity","operation":"insert","contentType":"CSV","lineEnding":"LF"}
HTTP/1.1 200
{
  "id": "750i8000006B7abAAC",
  "operation": "insert",
  "object": "Opportunity",
  "createdById": "005i8000003LGCvAAO",
  "createdDate": "2026-12-16T15:21:31.000+0000",
  "systemModstamp": "2026-12-16T15:21:31.000+0000",
  "state": "Open",
  "concurrencyMode": "Parallel",
  "contentType": "CSV",
  "apiVersion": 66,
  "contentUrl": "services/data/v66.0/jobs/ingest/750i8000006B7abAAC/batches",
  "lineEnding": "LF",
  "columnDelimiter": "COMMA"
}

### obs6b close job
PATCH /services/data/v66.0/jobs/ingest/750i8000006B7abAAC
{"state":"UploadComplete"}
HTTP/1.1 200
{
  "id": "750i8000006B7abAAC",
  "operation": "insert",
  "object": "Opportunity",
  "createdById": "005i8000003LGCvAAO",
  "createdDate": "2026-12-16T15:21:31.000+0000",
  "systemModstamp": "2026-12-16T15:21:31.000+0000",
  "state": "UploadComplete",
  "concurrencyMode": "Parallel",
  "contentType": "CSV",
  "apiVersion": 66
}

### obs6b master readback
GET /services/data/v66.0/query?q=SELECT+P65Total__c+FROM+Account+WHERE+Id='001i800000DvtmfAAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000DvtmfAAB"
      },
      "P65Total__c": 60
    }
  ]
}

### obs3f detail write over cap, master rule errorDisplayField=Description
PATCH /services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM
{"Amount":30}
HTTP/1.1 400
[
  {
    "message": "P65 master total over 100",
    "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
    "fields": [
      "Description"
    ]
  }
]

### obs3f control: master write over cap with errorDisplayField
PATCH /services/data/v66.0/sobjects/Account/001i800000Dvt57AAB
{"Description":"y"}
HTTP/1.1 204


### obs3f collections partial
POST /services/data/v66.0/composite/sobjects
{"allOrNone":false,"records":[{"attributes":{"type":"Opportunity"},"Name":"P65 3f","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000Dvt57AAB","Amount":50}]}
HTTP/1.1 200
[
  {
    "success": false,
    "errors": [
      {
        "statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
        "message": "P65 master total over 100",
        "fields": [
          "Description"
        ]
      }
    ]
  }
]

### obs3g composite allOrNone=true: Y 0->5 (over cap), then X rename only
POST /services/data/v66.0/composite
{"allOrNone":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":5}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Name":"P65 3e-X r"}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": [
        {
          "message": "P65 master total over 100",
          "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
          "fields": [
            "Description"
          ]
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "y"
    },
    {
      "body": [
        {
          "message": "P65 master total over 100",
          "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
          "fields": [
            "Description"
          ]
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "x"
    }
  ]
}

### obs3g composite allOrNone=true: X rename, then Y 0->5 (over cap)
POST /services/data/v66.0/composite
{"allOrNone":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Name":"P65 3e-X r"}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":5}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": [
        {
          "message": "P65 master total over 100",
          "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
          "fields": [
            "Description"
          ]
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "x"
    },
    {
      "body": [
        {
          "message": "P65 master total over 100",
          "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
          "fields": [
            "Description"
          ]
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "y"
    }
  ]
}

### obs3g composite allOrNone=true: Y 0->5, then Y 5->0 (in-between only)
POST /services/data/v66.0/composite
{"allOrNone":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":5}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y2","body":{"Amount":0}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": [
        {
          "message": "P65 master total over 100",
          "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
          "fields": [
            "Description"
          ]
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "y"
    },
    {
      "body": [
        {
          "errorCode": "PROCESSING_HALTED",
          "message": "The transaction was rolled back since another operation in the same transaction failed."
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "y2"
    }
  ]
}

### readback
GET /services/data/v66.0/query?q=SELECT+P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000Dvt57AAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
      },
      "P65Total__c": 100,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM"
            },
            "Name": "P65 3e-Y",
            "Amount": 0
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU"
            },
            "Name": "P65 3e-X",
            "Amount": 100
          }
        ]
      }
    }
  ]
}

### T1 composite allOrNone=false distinct records: Y 0->5 (105), X 100->95 (100)
POST /services/data/v66.0/composite
{"allOrNone":false,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":5}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Amount":95}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": [
        {
          "message": "P65 master total over 100",
          "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
          "fields": [
            "Description"
          ]
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "y"
    },
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "x"
    }
  ]
}

### readback
GET /services/data/v66.0/query?q=SELECT+P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000Dvt57AAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
      },
      "P65Total__c": 95,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM"
            },
            "Name": "P65 3e-Y",
            "Amount": 0
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU"
            },
            "Name": "P65 3e-X",
            "Amount": 95
          }
        ]
      }
    }
  ]
}

### T1 reset
PATCH /services/data/v66.0/composite/sobjects
{"allOrNone":true,"records":[{"attributes":{"type":"Opportunity"},"id":"006i8000003aFjZAAU","Amount":100},{"attributes":{"type":"Opportunity"},"id":"006i8000003aFV4AAM","Amount":0}]}
HTTP/1.1 200
[
  {
    "id": "006i8000003aFjZAAU",
    "success": true,
    "errors": []
  },
  {
    "id": "006i8000003aFV4AAM",
    "success": true,
    "errors": []
  }
]

### T2 composite allOrNone=true: Y 0->5, GET master, X 100->95
POST /services/data/v66.0/composite
{"allOrNone":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":5}},{"method":"GET","url":"/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB?fields=P65Total__c","referenceId":"g"},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Amount":95}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "y"
    },
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "x"
    },
    {
      "body": {
        "attributes": {
          "type": "Account",
          "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
        },
        "P65Total__c": 100,
        "Id": "001i800000Dvt57AAB"
      },
      "httpHeaders": {
        "ETag": "\"jvNdq/HOlwJDtEYPkrR8fQBUF7xA1+FB/CCrxYxLZ74=\""
      },
      "httpStatusCode": 200,
      "referenceId": "g"
    }
  ]
}

### readback
GET /services/data/v66.0/query?q=SELECT+P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000Dvt57AAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
      },
      "P65Total__c": 100,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM"
            },
            "Name": "P65 3e-Y",
            "Amount": 5
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU"
            },
            "Name": "P65 3e-X",
            "Amount": 95
          }
        ]
      }
    }
  ]
}

### T3 composite allOrNone=true: Y 0->5, X 100->95 (adjacent, distinct)
POST /services/data/v66.0/composite
{"allOrNone":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":5}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Amount":95}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "y"
    },
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "x"
    }
  ]
}

### readback
GET /services/data/v66.0/query?q=SELECT+P65Total__c,(SELECT+Name,Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000Dvt57AAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
      },
      "P65Total__c": 100,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM"
            },
            "Name": "P65 3e-Y",
            "Amount": 5
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU"
            },
            "Name": "P65 3e-X",
            "Amount": 95
          }
        ]
      }
    }
  ]
}

### T4 allOrNone=true collateSubrequests=false: X 95->100 (105), Y 5->0 (100)
POST /services/data/v66.0/composite
{"allOrNone":true,"collateSubrequests":false,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Amount":100}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":0}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": [
        {
          "message": "P65 master total over 100",
          "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION",
          "fields": [
            "Description"
          ]
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "x"
    },
    {
      "body": [
        {
          "errorCode": "PROCESSING_HALTED",
          "message": "The transaction was rolled back since another operation in the same transaction failed."
        }
      ],
      "httpHeaders": {},
      "httpStatusCode": 400,
      "referenceId": "y"
    }
  ]
}

### T5 allOrNone=true collateSubrequests=true (explicit), same
POST /services/data/v66.0/composite
{"allOrNone":true,"collateSubrequests":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Amount":100}},{"method":"GET","url":"/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB?fields=P65Total__c","referenceId":"g"},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":0}}]}
HTTP/1.1 200
{
  "compositeResponse": [
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "x"
    },
    {
      "body": null,
      "httpHeaders": {},
      "httpStatusCode": 204,
      "referenceId": "y"
    },
    {
      "body": {
        "attributes": {
          "type": "Account",
          "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
        },
        "P65Total__c": 100,
        "Id": "001i800000Dvt57AAB"
      },
      "httpHeaders": {
        "ETag": "\"odl/mviL+C8wF9Pbab61lGsnDU86F2bO9ONARcRH7a4=\""
      },
      "httpStatusCode": 200,
      "referenceId": "g"
    }
  ]
}

### T6 allOrNone=false collateSubrequests=true: X 100->105? (needs state)
GET /services/data/v66.0/query?q=SELECT+P65Total__c,(SELECT+Amount+FROM+Opportunities)+FROM+Account+WHERE+Id='001i800000Dvt57AAB'

HTTP/1.1 200
{
  "totalSize": 1,
  "done": true,
  "records": [
    {
      "attributes": {
        "type": "Account",
        "url": "/services/data/v66.0/sobjects/Account/001i800000Dvt57AAB"
      },
      "P65Total__c": 100,
      "Opportunities": {
        "totalSize": 2,
        "done": true,
        "records": [
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM"
            },
            "Amount": 0
          },
          {
            "attributes": {
              "type": "Opportunity",
              "url": "/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU"
            },
            "Amount": 100
          }
        ]
      }
    }
  ]
}

### T7 allOrNone=false collateSubrequests=true: Y 0->5 (105), X 100->95 (100)
POST /services/data/v66.0/composite
{"allOrNone":false,"collateSubrequests":true,"compositeRequest":[{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFV4AAM","referenceId":"y","body":{"Amount":5}},{"method":"PATCH","url":"/services/data/v66.0/sobjects/Opportunity/006i8000003aFjZAAU","referenceId":"x","body":{"Amount":95}}]}
HTTP/1.1 400
[
  {
    "message": "collateSubRequests must be true only with allOrNone true",
    "errorCode": "INVALID_API_INPUT"
  }
]

### obs6c create bulk job (150 queries per chunk)
POST /services/data/v66.0/jobs/ingest
{"object":"Opportunity","operation":"insert","contentType":"CSV","lineEnding":"LF"}
HTTP/1.1 200
{
  "id": "750i8000006BK3BAAW",
  "operation": "insert",
  "object": "Opportunity",
  "createdById": "005i8000003LGCvAAO",
  "createdDate": "2026-12-16T16:29:58.000+0000",
  "systemModstamp": "2026-12-16T16:29:58.000+0000",
  "state": "Open",
  "concurrencyMode": "Parallel",
  "contentType": "CSV",
  "apiVersion": 66,
  "contentUrl": "services/data/v66.0/jobs/ingest/750i8000006BK3BAAW/batches",
  "lineEnding": "LF",
  "columnDelimiter": "COMMA"
}

### obs6c close job
PATCH /services/data/v66.0/jobs/ingest/750i8000006BK3BAAW
{"state":"UploadComplete"}
HTTP/1.1 200
{
  "id": "750i8000006BK3BAAW",
  "operation": "insert",
  "object": "Opportunity",
  "createdById": "005i8000003LGCvAAO",
  "createdDate": "2026-12-16T16:29:58.000+0000",
  "systemModstamp": "2026-12-16T16:29:58.000+0000",
  "state": "UploadComplete",
  "concurrencyMode": "Parallel",
  "contentType": "CSV",
  "apiVersion": 66
}

### obs6c control REST loops=150
POST /services/data/v66.0/sobjects/Opportunity
{"Name":"P65 6c-rest","StageName":"Prospecting","CloseDate":"2027-01-31","AccountId":"001i800000DvVytAAF","P65Loops__c":150}
HTTP/1.1 400
[
  {
    "message": "We can't save this record because the “P65 Obs4 Query Loop” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: 1031698120-118335 (824709315)",
    "errorCode": "LIMIT_EXCEEDED",
    "fields": []
  }
]

```
