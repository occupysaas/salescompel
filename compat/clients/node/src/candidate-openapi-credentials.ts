// Plan 104 Named and External Credentials: SalesCompel's own Setup design,
// sourced from the plan's compatibility record.
const named = "/services/data/v65.0/candidate/namedCredentials";
const external = "/services/data/v65.0/candidate/externalCredentials";
export const credentialSource =
  "docs/compat/plan-104-named-credentials-callouts.md";
export const credentialOperations = [
  [named, "get", "candidateNamedCredentialsList", ["200"]],
  [named, "post", "candidateNamedCredentialsCreate", ["201"]],
  [named + "/{name}", "get", "candidateNamedCredentialsGet", ["200"]],
  [named + "/{name}", "patch", "candidateNamedCredentialsUpdate", ["200"]],
  [named + "/{name}", "delete", "candidateNamedCredentialsDelete", ["204"]],
  [
    named + "/{name}/secrets",
    "patch",
    "candidateNamedCredentialsSecretsUpdate",
    ["200"],
  ],
  [external, "get", "candidateExternalCredentialsList", ["200"]],
  [external, "post", "candidateExternalCredentialsCreate", ["201"]],
  [external + "/{name}", "get", "candidateExternalCredentialsGet", ["200"]],
  [
    external + "/{name}",
    "patch",
    "candidateExternalCredentialsUpdate",
    ["200"],
  ],
  [
    external + "/{name}",
    "delete",
    "candidateExternalCredentialsDelete",
    ["204"],
  ],
  [
    external + "/{name}/principals/{principal}/secrets",
    "patch",
    "candidateExternalCredentialPrincipalSecretsUpdate",
    ["200"],
  ],
] as const;

export function candidateCredentialOperation(path: string, id: string) {
  return credentialOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
