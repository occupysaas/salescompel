import { personAccounts } from "./candidate-person-accounts.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { dryRunFlows } from "./candidate-dry-run.ts";
import { extractLoadFlows } from "./candidate-load.ts";
import { lifecycleFlows } from "./candidate-lifecycle.ts";
import { bulkFlows } from "./candidate-bulk.ts";
import { accountHierarchyFlows } from "./candidate-account-hierarchy.ts";
import { formulaFieldFlows } from "./candidate-formula-fields.ts";
import { formulaDefaultFlows } from "./candidate-formula-defaults.ts";
import { duplicateRuleFlows } from "./candidate-duplicate-rules.ts";
import { uiApiFlows } from "./candidate-ui-api-steps.ts";
import { uiApiListFlows } from "./candidate-ui-api-list-steps.ts";
import { uiApiTrafficFlows } from "./candidate-ui-api-http.ts";
import { uiApiListTrafficFlows } from "./candidate-ui-api-lists-http.ts";

type Options = Parameters<typeof dryRunFlows>[1] &
  Parameters<typeof extractLoadFlows>[1] &
  Parameters<typeof lifecycleFlows>[1] &
  Parameters<typeof bulkFlows>[1] &
  Parameters<typeof accountHierarchyFlows>[1] &
  Parameters<typeof formulaFieldFlows>[1] &
  Parameters<typeof formulaDefaultFlows>[1] &
  Parameters<typeof duplicateRuleFlows>[1] &
  Parameters<typeof uiApiFlows>[1] &
  Parameters<typeof uiApiListFlows>[1] &
  Parameters<typeof uiApiTrafficFlows>[1] &
  Parameters<typeof uiApiListTrafficFlows>[1];

/** The flows behind laterOauthSteps (candidate-acceptance-oauth-steps.ts), in run order. */
export async function laterOauthFlows(c: GateContext, o: Options) {
  await dryRunFlows(c, o);
  await extractLoadFlows(c, o);
  await lifecycleFlows(c, o);
  await bulkFlows(c, o);
  await accountHierarchyFlows(c, o);
  await formulaFieldFlows(c, o);
  await formulaDefaultFlows(c, o);
  await duplicateRuleFlows(c, o);
  await personAccounts(c, o);
  await uiApiFlows(c, o);
  await uiApiListFlows(c, o);
  await uiApiTrafficFlows(c, o);
  await uiApiListTrafficFlows(c, o);
}
