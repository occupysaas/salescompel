// Plan 100 User Interface API lists (candidate design).
const listRecords = "/services/data/v65.0/ui-api/list-records/{listViewId}";
const listRecordsByName =
  "/services/data/v65.0/ui-api/list-records/{objectApiName}/{listViewApiName}";
const listUi =
  "/services/data/v65.0/ui-api/list-ui/{listViewIdOrObjectApiName}";
const listUiByName =
  "/services/data/v65.0/ui-api/list-ui/{objectApiName}/{listViewApiName}";
const plan100Source = "docs/compat/plan-100-ui-api-lists.md";
export const plan100Sources: Record<string, string> = {
  [listRecords]: plan100Source,
  [listRecordsByName]: plan100Source,
  [listUi]: plan100Source,
  [listUiByName]: plan100Source,
};
export const plan100Expected = [
  [listRecords, "get", "uiApiListRecordsGet"],
  [listRecords, "post", "uiApiListRecordsPost"],
  [listRecordsByName, "get", "uiApiListRecordsByNameGet"],
  [listRecordsByName, "post", "uiApiListRecordsByNamePost"],
  [listUi, "get", "uiApiListUiGet"],
  [listUiByName, "get", "uiApiListUiByNameGet"],
];
