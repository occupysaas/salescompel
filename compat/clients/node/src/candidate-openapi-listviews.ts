const base = "/services/data/v65.0";
const reads = base + "/sobjects/{object}/listviews";
const writes = base + "/candidate/sobjects/{object}/listviews";
export const listViewOperations = [
  [writes, "get", "candidateListViewDefinitions", ["200"]],
  [writes + "/{id}", "get", "candidateListViewDefinition", ["200"]],
  [reads, "get", "listViews", ["200"]],
  [reads + "/recent", "get", "recentListViews", ["200"]],
  [reads + "/{id}", "get", "getListView", ["200"]],
  [reads + "/{id}/describe", "get", "describeListView", ["200"]],
  [reads + "/{id}/results", "get", "listViewResults", ["200"]],
  [writes, "post", "createListView", ["201"]],
  [writes + "/{id}", "patch", "updateListView", ["204"]],
  [writes + "/{id}", "delete", "deleteListView", ["204"]],
  [writes + "/{id}/soql", "get", "listViewSOQL", ["200"]],
] as const;
export function candidateListViewSource(path: string, id: string) {
  return listViewOperations.some(
    ([p, , operation]) =>
      p.startsWith(writes) && p === path && operation === id,
  );
}
