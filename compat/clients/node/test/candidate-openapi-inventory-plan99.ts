// Plan 99 User Interface API (candidate design).
const record = "/services/data/v65.0/ui-api/records/{recordId}";
const recordBatch = "/services/data/v65.0/ui-api/records/batch/{recordIds}";
const objectInfos = "/services/data/v65.0/ui-api/object-info";
const objectInfo = "/services/data/v65.0/ui-api/object-info/{objectApiName}";
const objectInfoBatch =
  "/services/data/v65.0/ui-api/object-info/batch/{objectApiNames}";
const picklistValues =
  "/services/data/v65.0/ui-api/object-info/{objectApiName}/picklist-values/{recordTypeId}";
const picklistValuesField =
  "/services/data/v65.0/ui-api/object-info/{objectApiName}/picklist-values/{recordTypeId}/{fieldApiName}";
const layout = "/services/data/v65.0/ui-api/layout/{objectApiName}";
const plan99Source = "docs/compat/plan-99-ui-api-records.md";
export const plan99Sources: Record<string, string> = {
  [record]: plan99Source,
  [recordBatch]: plan99Source,
  [objectInfos]: plan99Source,
  [objectInfo]: plan99Source,
  [objectInfoBatch]: plan99Source,
  [picklistValues]: plan99Source,
  [picklistValuesField]: plan99Source,
  [layout]: plan99Source,
};
export const plan99Expected = [
  [record, "get", "uiApiRecordGet"],
  [recordBatch, "get", "uiApiRecordBatchGet"],
  [objectInfos, "get", "uiApiObjectInfoDirectoryGet"],
  [objectInfo, "get", "uiApiObjectInfoGet"],
  [objectInfoBatch, "get", "uiApiObjectInfoBatchGet"],
  [picklistValues, "get", "uiApiPicklistValuesGet"],
  [picklistValuesField, "get", "uiApiPicklistValuesFieldGet"],
  [layout, "get", "uiApiLayoutGet"],
];
