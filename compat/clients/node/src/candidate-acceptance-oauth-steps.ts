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
import { limitSteps } from "./candidate-limits-steps.ts";

/** Steps the OAuth worker records after the quote steps, in run order. */
export const laterOauthSteps = [
  ...metadataSteps,
  ...validationRuleSteps,
  ...rollupSteps,
  ...flowSteps,
  ...orderSteps,
  ...assignmentSteps,
  ...workflowSteps,
  ...processSteps,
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
  ...limitSteps,
];
