# Metadata deploy and retrieve subset

## Why

An administrator moving off Salesforce wants to point the unmodified Salesforce CLI at SalesCompel and run `sf project deploy start` and `sf project retrieve start`, so that custom objects, fields, record types, profiles, permission sets and layouts carry over.

## What Changes

Add the Metadata API subset the CLI calls: SOAP `describeMetadata`, `listMetadata`, `deploy`, `checkDeployStatus`, `retrieve` and `checkRetrieveStatus`, and the REST deploy request. Apply CustomObject, CustomField, RecordType, Profile, PermissionSet and Layout. Store every other component and return it on retrieve, reporting it as stored in the deploy result. Make record types real: a `RecordType` object, `RecordTypeId` on records and `recordTypeInfos` in describe. A failed deploy and every dry run change nothing.

## Impact

New and upgraded tenants get metadata job, component, remainder and record type storage, and the record type tables. Source tracking, scratch orgs, sandboxes, packages, quick deploy, cancel, the CRUD Metadata calls, REST retrieve, running tests and writing record types through the data API are outside this change. The [compatibility record](../../../docs/compat/plan-35-metadata-subset.md) gives the observation of the unmodified CLI, the decisions D35-01 to D35-08 and the gaps G35-01 to G35-11.
