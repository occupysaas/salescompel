// Plan 99: the User Interface API (records, object info, layouts).
const record = "/services/data/v65.0/ui-api/records/{recordId}";
const recordBatch = "/services/data/v65.0/ui-api/records/batch/{recordIds}";
export const uiApiSource = "docs/compat/plan-99-ui-api-records.md";
export const uiApiOperations = [
  [record, "get", "uiApiRecordGet", ["200"]],
  [recordBatch, "get", "uiApiRecordBatchGet", ["200"]],
] as const;

export function isUiApiOperation(path: string, id: string) {
  return uiApiOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
