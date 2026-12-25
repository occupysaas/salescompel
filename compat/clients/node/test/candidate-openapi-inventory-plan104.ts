// Plan 104 Named and External Credentials: SalesCompel's own Setup design.
const source = "docs/compat/plan-104-named-credentials-callouts.md";
const named = "/services/data/v65.0/candidate/namedCredentials";
const external = "/services/data/v65.0/candidate/externalCredentials";
export const plan104Sources: Record<string, string> = {
  [named]: source,
  [named + "/{name}"]: source,
  [named + "/{name}/secrets"]: source,
  [external]: source,
  [external + "/{name}"]: source,
  [external + "/{name}/principals/{principal}/secrets"]: source,
};
export const plan104Expected = [
  [named, "get", "candidateNamedCredentialsList"],
  [named, "post", "candidateNamedCredentialsCreate"],
  [named + "/{name}", "get", "candidateNamedCredentialsGet"],
  [named + "/{name}", "patch", "candidateNamedCredentialsUpdate"],
  [named + "/{name}", "delete", "candidateNamedCredentialsDelete"],
  [
    named + "/{name}/secrets",
    "patch",
    "candidateNamedCredentialsSecretsUpdate",
  ],
  [external, "get", "candidateExternalCredentialsList"],
  [external, "post", "candidateExternalCredentialsCreate"],
  [external + "/{name}", "get", "candidateExternalCredentialsGet"],
  [external + "/{name}", "patch", "candidateExternalCredentialsUpdate"],
  [external + "/{name}", "delete", "candidateExternalCredentialsDelete"],
  [
    external + "/{name}/principals/{principal}/secrets",
    "patch",
    "candidateExternalCredentialPrincipalSecretsUpdate",
  ],
];
