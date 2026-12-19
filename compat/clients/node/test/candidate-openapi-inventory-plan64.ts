// Plan 64 default-value formulas: SalesCompel's own design.
const path = "/services/data/v65.0/candidate/sobjects/{object}/defaultValues";
export const plan64Sources: Record<string, string> = {
  [path]: "candidate",
};
export const plan64Expected = [[path, "get", "candidateDefaultValues"]];
