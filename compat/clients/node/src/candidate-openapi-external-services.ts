// Plan 105 External Services: SalesCompel's own Setup design, sourced from
// the plan's compatibility record.
const services = "/services/data/v65.0/candidate/externalServices";
export const externalServiceSource =
  "docs/compat/plan-105-external-services.md";
export const externalServiceOperations = [
  [services, "get", "candidateExternalServicesList", ["200"]],
  [services, "post", "candidateExternalServicesCreate", ["201", "413"]],
  [services + "/{name}", "get", "candidateExternalServicesGet", ["200"]],
  [
    services + "/{name}",
    "patch",
    "candidateExternalServicesUpdate",
    ["200", "413"],
  ],
  [services + "/{name}", "delete", "candidateExternalServicesDelete", ["204"]],
  [
    services + "/{name}/document",
    "get",
    "candidateExternalServicesDocument",
    ["200"],
  ],
  [
    services + "/{name}/source",
    "get",
    "candidateExternalServicesSource",
    ["200"],
  ],
  [
    services + "/validate",
    "post",
    "candidateExternalServicesValidate",
    ["200", "413"],
  ],
  [
    services + "/httpCallout/infer",
    "post",
    "candidateExternalServicesInfer",
    ["200", "413"],
  ],
] as const;

export function candidateExternalServiceOperation(path: string, id: string) {
  return externalServiceOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
