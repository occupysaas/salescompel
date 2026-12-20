<Workflow xmlns="http://soap.sforce.com/2006/04/metadata">
 <fieldUpdates><fullName>Next</fullName><field>NextStep</field><literalValue>done</literalValue><operation>Literal</operation><reevaluateOnChange>true</reevaluateOnChange></fieldUpdates>
 <tasks><fullName>Call</fullName><assignedTo>agent</assignedTo><assignedToType>user</assignedToType><subject>Call back</subject><description>Today</description><priority>High</priority><status>Open</status><offsetFromField>Opportunity.CloseDate</offsetFromField><dueDateOffset>-2</dueDateOffset><notifyAssignee>true</notifyAssignee></tasks>
 <alerts><fullName>Mail</fullName></alerts>
 <rules><fullName>Follow up</fullName><actions><name>Next</name><type>FieldUpdate</type></actions><active>true</active><booleanFilter>1</booleanFilter><criteriaItems><field>Opportunity.Name</field><operation>startsWith</operation><value>P73</value></criteriaItems><triggerType>onCreateOrTriggeringUpdate</triggerType>
 <workflowTimeTriggers><actions><name>Call</name><type>Task</type></actions><timeLength>-2</timeLength><workflowTimeTriggerUnit>Days</workflowTimeTriggerUnit><offsetFromField>Opportunity.CloseDate</offsetFromField></workflowTimeTriggers>
 <workflowTimeTriggers><timeLength>1</timeLength><workflowTimeTriggerUnit>Hours</workflowTimeTriggerUnit></workflowTimeTriggers></rules>
 <fieldUpdates><fullName>Manager</fullName><field>OwnerId</field><lookupValue>user@example.org</lookupValue><lookupValueType>User</lookupValueType><notifyAssignee>true</notifyAssignee><operation>LookupValue</operation><targetObject>Account</targetObject></fieldUpdates>
 <fieldUpdates><fullName>Computed</fullName><operation>Formula</operation><formula>Amount &gt; 1</formula></fieldUpdates>
 <outboundMessages><fullName>Mail</fullName></outboundMessages>
 <knowledgePublishes><fullName>Publish</fullName></knowledgePublishes>
 <flowActions><fullName>RunFlow</fullName></flowActions>
 <flowAutomation><fullName>RunFlow</fullName></flowAutomation>
 <send><fullName>Send</fullName></send>
 <rules><fullName>Formula rule</fullName><triggerType>onAllChanges</triggerType><formula>Amount &gt; 10</formula><actions><type>FlowAutomation</type><name>RunFlow</name></actions></rules>
 <unknown><ignored/></unknown>
</Workflow>
