// Plan 100: the User Interface API's lists (list records).
const listRecords = "/services/data/v65.0/ui-api/list-records/{listViewId}";
const listRecordsByName =
  "/services/data/v65.0/ui-api/list-records/{objectApiName}/{listViewApiName}";
export const uiApiListSource = "docs/compat/plan-100-ui-api-lists.md";
export const uiApiListOperations = [
  [listRecords, "get", "uiApiListRecordsGet", ["200"]],
  [listRecords, "post", "uiApiListRecordsPost", ["200"]],
  [listRecordsByName, "get", "uiApiListRecordsByNameGet", ["200"]],
  [listRecordsByName, "post", "uiApiListRecordsByNamePost", ["200"]],
] as const;

export function isUiApiListOperation(path: string, id: string) {
  return uiApiListOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
