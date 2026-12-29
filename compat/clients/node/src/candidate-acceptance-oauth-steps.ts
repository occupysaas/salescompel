import type { ParsedResult } from "./candidate-acceptance-contract.ts";
import { metadataSteps } from "./candidate-metadata-steps.ts";
import { validationRuleSteps } from "./candidate-validation-rules-steps.ts";
import { orderSteps } from "./candidate-order-steps.ts";
import { rollupSteps } from "./candidate-rollup-steps.ts";
import { flowSteps } from "./candidate-flow-steps.ts";
import { assignmentSteps } from "./candidate-assignment-steps.ts";
import { workflowSteps } from "./candidate-workflow-steps.ts";
import { processSteps } from "./candidate-process-steps.ts";
import { dryRunSteps } from "./candidate-dry-run.ts";
import { extractSteps } from "./candidate-extract.ts";
import { loadSteps, reconcileSteps } from "./candidate-load.ts";
import { lifecycleSteps } from "./candidate-lifecycle.ts";
import { bulkSteps } from "./candidate-bulk.ts";
import { accountHierarchySteps } from "./candidate-account-hierarchy.ts";
import { formulaFieldSteps } from "./candidate-formula-fields.ts";
import { formulaDefaultSteps } from "./candidate-formula-defaults.ts";
import { duplicateRuleSteps } from "./candidate-duplicate-rules.ts";
import { uiApiSteps } from "./candidate-ui-api-steps.ts";
import { uiApiListSteps } from "./candidate-ui-api-list-steps.ts";
import { uiApiTrafficSteps } from "./candidate-ui-api-http.ts";
import { uiApiListTrafficSteps } from "./candidate-ui-api-lists-http.ts";

/** Steps that metadataFlows records, part of the oauth gate, in run order. */
export const metadataFlowSteps = [
  ...metadataSteps,
  ...validationRuleSteps,
  ...rollupSteps,
  ...flowSteps,
  ...orderSteps,
  ...assignmentSteps,
  ...workflowSteps,
  ...processSteps,
];

/** Steps of the data gate: the OAuth worker's later client flows, in run order. */
export const laterOauthSteps = [
  ...dryRunSteps,
  ...extractSteps,
  ...loadSteps,
  ...reconcileSteps,
  ...lifecycleSteps,
  ...bulkSteps,
  ...accountHierarchySteps,
  ...formulaFieldSteps,
  ...formulaDefaultSteps,
  ...duplicateRuleSteps,
  "accounts/person-accounts",
  ...uiApiSteps,
  ...uiApiListSteps,
  ...uiApiTrafficSteps,
  ...uiApiListTrafficSteps,
];

/** The steps that belong to one of the two gates the OAuth worker serves. */
export const partSteps = (
  tests: ParsedResult["tests"],
  part: "oauth" | "data",
) =>
  tests.filter(({ id }) => laterOauthSteps.includes(id) === (part === "data"));
