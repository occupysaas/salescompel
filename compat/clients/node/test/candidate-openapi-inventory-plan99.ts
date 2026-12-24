// Plan 99 User Interface API (candidate design).
const records = "/services/data/v65.0/ui-api/records";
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
const recordUi = "/services/data/v65.0/ui-api/record-ui/{recordIds}";
const layout = "/services/data/v65.0/ui-api/layout/{objectApiName}";
const plan99Source = "docs/compat/plan-99-ui-api-records.md";
export const plan99Sources: Record<string, string> = {
  [records]: plan99Source,
  [record]: plan99Source,
  [recordBatch]: plan99Source,
  [objectInfos]: plan99Source,
  [objectInfo]: plan99Source,
  [objectInfoBatch]: plan99Source,
  [picklistValues]: plan99Source,
  [picklistValuesField]: plan99Source,
  [recordUi]: plan99Source,
  [layout]: plan99Source,
};
export const plan99Expected = [
  [records, "post", "uiApiRecordCreate"],
  [record, "get", "uiApiRecordGet"],
  [record, "patch", "uiApiRecordUpdate"],
  [record, "delete", "uiApiRecordDelete"],
  [recordBatch, "get", "uiApiRecordBatchGet"],
  [objectInfos, "get", "uiApiObjectInfoDirectoryGet"],
  [objectInfo, "get", "uiApiObjectInfoGet"],
  [objectInfoBatch, "get", "uiApiObjectInfoBatchGet"],
  [picklistValues, "get", "uiApiPicklistValuesGet"],
  [picklistValuesField, "get", "uiApiPicklistValuesFieldGet"],
  [recordUi, "get", "uiApiRecordUiGet"],
  [layout, "get", "uiApiLayoutGet"],
];
