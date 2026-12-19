child: deploy Succeeded; v8 activate: HTTP/1.1 204 
missing: deploy Failed | Call (Subflow) - The flow P71_Nowhere doesn't exist.
triggered: deploy Failed | Call (Subflow) - A Subflow element can’t reference a schedule-triggered flow or a record-triggered flow that runs before the record is saved. Remove the “P65_Obs2_OppStage” Subflow element or change its referenced flow.
badinput: deploy Succeeded; v24 activate: HTTP/1.1 204 
noninput: deploy Succeeded; v25 activate: HTTP/1.1 204 
badoutput: deploy Succeeded; v26 activate: HTTP/1.1 204 
typemismatch: deploy Succeeded; v27 activate: HTTP/1.1 400 [   {     "message": "Call (Subflow) - The type for the input parameter \"num\" doesn't match the type for the assigned value.",     "errorCode": "FLOW_EXCEPTION",     "fields": [],     "extendedErrorDetails": [       {         "erroneousElementApiName": "Call",         "erroneousElementType": "Subflow",         "erroneousFields": null,         "extendedErrorCode": "INPUTPARAM_INCOMPATIBLE_DATATYPE",         "parameterName": "num",         "severity": "WARNING_BLOCK_ACTIVATION"       }     ]   } ] 
self: deploy Failed | The flow has a subflow which refers to a parent flow. Cycles of subflows are not allowed.
faultconn: deploy Failed | Error parsing file: Element {http://soap.sforce.com/2006/04/metadata}faultConnector invalid at this location in type FlowSubflow
auto_outputs: deploy Succeeded; v27 activate: HTTP/1.1 400 [   {     "message": "Use (Assignment) - The element has an invalid reference to \"Call.Outputs.outText\".",     "errorCode": "FLOW_EXCEPTION",     "fields": [],     "extendedErrorDetails": [       {         "elementName": "Call.Outputs.outText",         "erroneousElementApiName": "Use",         "erroneousElementType": "Assignment",         "erroneousFields": null,         "extendedErrorCode": "ELEMENT_INVALID_REFERENCE",         "severity": "WARNING_BLOCK_ACTIVATION"       }     ]   } ] 
auto_plain: deploy Succeeded; v27 activate: HTTP/1.1 204 
mail_norecipient: deploy Succeeded; v28 activate: HTTP/1.1 400 [   {     "message": "Mail (Action) - Provide at least one email recipient.",     "errorCode": "FLOW_EXCEPTION",     "fields": [],     "extendedErrorDetails": [       {         "cause": {           "erroneousElementApiName": null,           "erroneousElementType": null,           "erroneousFields": null,           "extendedErrorCode": "MISSING_EMAIL_RECIPIENTS",           "severity": "WARNING_BLOCK_ACTIVATION"         },         "erroneousElementApiName": "Mail",         "erroneousElementType": "ActionCall",         "erroneousFields": null,         "extendedErrorCode": "ACTIONCALL_INPUT_VALIDATION_FAILED",         "severity": "WARNING_BLOCK_ACTIVATION"       }     ]   } ] 
mail_nosubject: deploy Succeeded; v28 activate: HTTP/1.1 204 
mail_badinput: deploy Succeeded; v29 activate: HTTP/1.1 204 
run: deploy Failed | Error parsing file: Element recordCreates is duplicated at this location in type Flow
mail_ok: deploy Succeeded; v30 activate: HTTP/1.1 204 
mail_rollback: deploy Succeeded; v31 activate: HTTP/1.1 204 
mail_bad: deploy Failed | Duplicate developer name: caught
run: deploy Failed | Error parsing file: Element recordCreates is duplicated at this location in type Flow
child: deploy Succeeded; v9 activate: HTTP/1.1 204 
run: deploy Succeeded; v32 activate: HTTP/1.1 204 
mail_ok: deploy Succeeded; v33 activate: HTTP/1.1 204 
mail_rollback: deploy Succeeded; v34 activate: HTTP/1.1 204 
mail_bad: deploy Succeeded; v35 activate: HTTP/1.1 204 
run: deploy Succeeded; v36 activate: HTTP/1.1 204 
