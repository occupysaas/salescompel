// Plan 82 territories: running the active model's assignment rules from
// Setup (candidate design). The territory objects use the record APIs.
const runRules = "/services/data/v65.0/candidate/territories/runRules";
export const territoryOperations = [
  [runRules, "post", "candidateTerritoriesRunRules", ["200"]],
] as const;

export function candidateTerritorySource(path: string, id: string) {
  return territoryOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
