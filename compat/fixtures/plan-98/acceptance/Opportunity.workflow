<?xml version="1.0" encoding="UTF-8"?>
<Workflow xmlns="http://soap.sforce.com/2006/04/metadata">
    <outboundMessages>
        <fullName>{{RULE}}_Notify</fullName>
        <apiVersion>65.0</apiVersion>
        <description>Tells the listener of a test about a new deal</description>
        <endpointUrl>{{ENDPOINT}}</endpointUrl>
        <fields>Id</fields>
        <fields>Name</fields>
        <fields>CloseDate</fields>
        <fields>Amount</fields>
        <fields>NextStep</fields>
        <includeSessionId>false</includeSessionId>
        <integrationUser>{{USER}}</integrationUser>
        <name>P98 Notify</name>
        <protected>false</protected>
        <useDeadLetterQueue>false</useDeadLetterQueue>
    </outboundMessages>
    <rules>
        <fullName>{{RULE}}</fullName>
        <actions>
            <name>{{RULE}}_Notify</name>
            <type>OutboundMessage</type>
        </actions>
        <active>true</active>
        <criteriaItems>
            <field>Opportunity.Name</field>
            <operation>startsWith</operation>
            <value>{{PREFIX}}</value>
        </criteriaItems>
        <triggerType>onCreateOnly</triggerType>
    </rules>
</Workflow>
