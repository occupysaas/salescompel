// Plan 30 operations and their x-source labels (docs/compat/plan-30-record-lifecycle.md).
const base = "/services/data/v65.0";
export const plan30Sources: Record<string, string> = {
  [base + "/queryAll"]: "observed",
  [base + "/queryAll/{locator}"]: "observed",
  [base + "/sobjects/{object}/updated"]: "observed",
  [base + "/sobjects/{object}/deleted"]: "observed",
  [base + "/limits"]: "observed",
  "/services/Soap/u/65.0": "assumed",
  [base + "/candidate/recyclebin"]: "candidate",
  [base + "/candidate/recyclebin/undelete"]: "candidate",
  [base + "/candidate/recyclebin/empty"]: "candidate",
};
export const plan30Expected = [
  [base + "/queryAll", "get", "candidateQueryAll"],
  [base + "/queryAll/{locator}", "get", "candidateQueryAllMore"],
  [base + "/sobjects/{object}/updated", "get", "candidateUpdated"],
  [base + "/sobjects/{object}/deleted", "get", "candidateDeleted"],
  [base + "/limits", "get", "candidateLimits"],
  ["/services/Soap/u/65.0", "post", "candidatePartnerSoap"],
  [base + "/candidate/recyclebin", "get", "candidateRecycleBinList"],
  [
    base + "/candidate/recyclebin/undelete",
    "post",
    "candidateRecycleBinUndelete",
  ],
  [base + "/candidate/recyclebin/empty", "post", "candidateRecycleBinEmpty"],
];
