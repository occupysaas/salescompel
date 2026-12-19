// Plan 82 territories: SalesCompel's own design.
const runRules = "/services/data/v65.0/candidate/territories/runRules";
export const plan82Sources: Record<string, string> = {
  [runRules]: "candidate",
};
export const plan82Expected = [
  [runRules, "post", "candidateTerritoriesRunRules"],
];
