// Plan 100: the User Interface API's lists (list records, list UI, recent lists).
const listRecords = "/services/data/v65.0/ui-api/list-records/{listViewId}";
const listRecordsByName =
  "/services/data/v65.0/ui-api/list-records/{objectApiName}/{listViewApiName}";
const listUi =
  "/services/data/v65.0/ui-api/list-ui/{listViewIdOrObjectApiName}";
const listUiByName =
  "/services/data/v65.0/ui-api/list-ui/{objectApiName}/{listViewApiName}";
const mruListInfo = "/services/data/v65.0/ui-api/mru-list-info/{objectApiName}";
const mruListRecords =
  "/services/data/v65.0/ui-api/mru-list-records/{objectApiName}";
const mruListUi = "/services/data/v65.0/ui-api/mru-list-ui/{objectApiName}";
const relatedInfoSummary =
  "/services/data/v65.0/ui-api/related-list-info/{parentObjectApiName}";
const relatedInfo =
  "/services/data/v65.0/ui-api/related-list-info/{parentObjectApiName}/{relatedListId}";
const relatedInfoBatch =
  "/services/data/v65.0/ui-api/related-list-info/batch/{parentObjectApiName}/{relatedListNames}";
const relatedRecords =
  "/services/data/v65.0/ui-api/related-list-records/{parentRecordId}/{relatedListId}";
const relatedRecordsBatch =
  "/services/data/v65.0/ui-api/related-list-records/batch/{parentRecordId}/{relatedListIds}";
const relatedBatchPost =
  "/services/data/v65.0/ui-api/related-list-records/batch/{parentRecordId}";
const lookups =
  "/services/data/v65.0/ui-api/lookups/{objectApiName}/{fieldApiName}";
export const uiApiListSource = "docs/compat/plan-100-ui-api-lists.md";
export const uiApiListOperations = [
  [listRecords, "get", "uiApiListRecordsGet", ["200"]],
  [listRecords, "post", "uiApiListRecordsPost", ["200"]],
  [listRecordsByName, "get", "uiApiListRecordsByNameGet", ["200"]],
  [listRecordsByName, "post", "uiApiListRecordsByNamePost", ["200"]],
  [listUi, "get", "uiApiListUiGet", ["200"]],
  [listUiByName, "get", "uiApiListUiByNameGet", ["200"]],
  [mruListInfo, "get", "uiApiMruListInfoGet", ["200"]],
  [mruListRecords, "get", "uiApiMruListRecordsGet", ["200"]],
  [mruListUi, "get", "uiApiMruListUiGet", ["200"]],
  [relatedInfoSummary, "get", "uiApiRelatedListInfoSummaryGet", ["200"]],
  [relatedInfo, "get", "uiApiRelatedListInfoGet", ["200"]],
  [relatedInfoBatch, "get", "uiApiRelatedListInfoBatchGet", ["200"]],
  [relatedRecords, "get", "uiApiRelatedListRecordsGet", ["200"]],
  [relatedRecords, "post", "uiApiRelatedListRecordsPost", ["200"]],
  [relatedRecordsBatch, "get", "uiApiRelatedListRecordsBatchGet", ["200"]],
  [relatedBatchPost, "post", "uiApiRelatedListRecordsBatchPost", ["200"]],
  [lookups, "post", "uiApiLookupsPost", ["200"]],
] as const;

export function isUiApiListOperation(path: string, id: string) {
  return uiApiListOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
