// Plan 105 External Services: SalesCompel's own Setup design.
const source = "docs/compat/plan-105-external-services.md";
const services = "/services/data/v65.0/candidate/externalServices";
export const plan105Sources: Record<string, string> = {
  [services]: source,
  [services + "/{name}"]: source,
  [services + "/{name}/document"]: source,
  [services + "/{name}/source"]: source,
  [services + "/validate"]: source,
  [services + "/httpCallout/infer"]: source,
};
export const plan105Expected = [
  [services, "get", "candidateExternalServicesList"],
  [services, "post", "candidateExternalServicesCreate"],
  [services + "/{name}", "get", "candidateExternalServicesGet"],
  [services + "/{name}", "patch", "candidateExternalServicesUpdate"],
  [services + "/{name}", "delete", "candidateExternalServicesDelete"],
  [services + "/{name}/document", "get", "candidateExternalServicesDocument"],
  [services + "/{name}/source", "get", "candidateExternalServicesSource"],
  [services + "/validate", "post", "candidateExternalServicesValidate"],
  [services + "/httpCallout/infer", "post", "candidateExternalServicesInfer"],
];
