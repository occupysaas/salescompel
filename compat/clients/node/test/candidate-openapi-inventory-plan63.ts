// Plan 63 roll-up summary fields: SalesCompel's own design.
const path = "/services/data/v65.0/candidate/sobjects/{object}/rollups";
export const plan63Sources: Record<string, string> = {
  [path]: "candidate",
};
export const plan63Expected = [[path, "get", "candidateRollups"]];
