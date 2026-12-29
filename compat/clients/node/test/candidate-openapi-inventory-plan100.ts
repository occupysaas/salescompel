// Plan 100 User Interface API lists (candidate design).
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
const plan100Source = "docs/compat/plan-100-ui-api-lists.md";
export const plan100Sources: Record<string, string> = {
  [listRecords]: plan100Source,
  [listRecordsByName]: plan100Source,
  [listUi]: plan100Source,
  [listUiByName]: plan100Source,
  [mruListInfo]: plan100Source,
  [mruListRecords]: plan100Source,
  [mruListUi]: plan100Source,
  [relatedInfoSummary]: plan100Source,
  [relatedInfo]: plan100Source,
  [relatedInfoBatch]: plan100Source,
  [relatedRecords]: plan100Source,
  [relatedRecordsBatch]: plan100Source,
  [relatedBatchPost]: plan100Source,
  [lookups]: plan100Source,
};
export const plan100Expected = [
  [listRecords, "get", "uiApiListRecordsGet"],
  [listRecords, "post", "uiApiListRecordsPost"],
  [listRecordsByName, "get", "uiApiListRecordsByNameGet"],
  [listRecordsByName, "post", "uiApiListRecordsByNamePost"],
  [listUi, "get", "uiApiListUiGet"],
  [listUiByName, "get", "uiApiListUiByNameGet"],
  [mruListInfo, "get", "uiApiMruListInfoGet"],
  [mruListRecords, "get", "uiApiMruListRecordsGet"],
  [mruListUi, "get", "uiApiMruListUiGet"],
  [relatedInfoSummary, "get", "uiApiRelatedListInfoSummaryGet"],
  [relatedInfo, "get", "uiApiRelatedListInfoGet"],
  [relatedInfoBatch, "get", "uiApiRelatedListInfoBatchGet"],
  [relatedRecords, "get", "uiApiRelatedListRecordsGet"],
  [relatedRecords, "post", "uiApiRelatedListRecordsPost"],
  [relatedRecordsBatch, "get", "uiApiRelatedListRecordsBatchGet"],
  [relatedBatchPost, "post", "uiApiRelatedListRecordsBatchPost"],
  [lookups, "post", "uiApiLookupsPost"],
];
