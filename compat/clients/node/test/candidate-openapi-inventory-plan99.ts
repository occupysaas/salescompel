// Plan 99 User Interface API (candidate design).
const record = "/services/data/v65.0/ui-api/records/{recordId}";
const recordBatch = "/services/data/v65.0/ui-api/records/batch/{recordIds}";
const plan99Source = "docs/compat/plan-99-ui-api-records.md";
export const plan99Sources: Record<string, string> = {
  [record]: plan99Source,
  [recordBatch]: plan99Source,
};
export const plan99Expected = [
  [record, "get", "uiApiRecordGet"],
  [recordBatch, "get", "uiApiRecordBatchGet"],
];
