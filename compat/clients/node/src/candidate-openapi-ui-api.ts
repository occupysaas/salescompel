// Plan 99: the User Interface API (records, object info, layouts).
import { uiApiListOperations } from "./candidate-openapi-ui-api-lists.ts";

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
export const uiApiSource = "docs/compat/plan-99-ui-api-records.md";
export const uiApiOperations = [
  [records, "post", "uiApiRecordCreate", ["201", "204"]],
  [record, "get", "uiApiRecordGet", ["200"]],
  [record, "patch", "uiApiRecordUpdate", ["200", "204"]],
  [record, "delete", "uiApiRecordDelete", ["204"]],
  [recordBatch, "get", "uiApiRecordBatchGet", ["200"]],
  [objectInfos, "get", "uiApiObjectInfoDirectoryGet", ["200"]],
  [objectInfo, "get", "uiApiObjectInfoGet", ["200"]],
  [objectInfoBatch, "get", "uiApiObjectInfoBatchGet", ["200"]],
  [picklistValues, "get", "uiApiPicklistValuesGet", ["200"]],
  [picklistValuesField, "get", "uiApiPicklistValuesFieldGet", ["200"]],
  [recordUi, "get", "uiApiRecordUiGet", ["200"]],
  [layout, "get", "uiApiLayoutGet", ["200"]],
] as const;

// Every served UI API operation: Plan 99's and Plan 100's.
export const uiApiServedOperations = [
  ...uiApiOperations,
  ...uiApiListOperations,
];

export function isUiApiOperation(path: string, id: string) {
  return uiApiOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
