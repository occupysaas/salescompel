import { permissionFlows } from "./candidate-permissions.ts";
import { sharingFlows } from "./candidate-sharing.ts";
import { leadFlows } from "./candidate-leads.ts";
import { reportsFlows } from "./candidate-reports.ts";
import { searchFlows } from "./candidate-search.ts";
import { opportunityFlows } from "./candidate-opportunities.ts";
import { campaignFlows } from "./candidate-campaigns.ts";
import { activityFlows } from "./candidate-activities.ts";
import { emailFlows } from "./candidate-email.ts";
import { quoteFlows } from "./candidate-quotes.ts";
import { dailyAllowanceFlow } from "./candidate-limits.ts";
import { productFlows } from "./candidate-products.ts";
import { layoutFlows } from "./candidate-layouts.ts";
import { metadataFlows } from "./candidate-metadata.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";

type Options = Parameters<typeof metadataFlows>[1] &
  Parameters<typeof permissionFlows>[1] &
  Parameters<typeof sharingFlows>[1] &
  Parameters<typeof reportsFlows>[1] &
  Parameters<typeof searchFlows>[1] &
  Parameters<typeof opportunityFlows>[1] &
  Parameters<typeof campaignFlows>[1] &
  Parameters<typeof activityFlows>[1] &
  Parameters<typeof emailFlows>[1] &
  Parameters<typeof quoteFlows>[1] &
  Parameters<typeof productFlows>[1] &
  Parameters<typeof layoutFlows>[1] &
  Parameters<typeof leadFlows>[1];

/** The client flows of the oauth gate after its sign-in checks, in run order. */
export async function firstOauthFlows(c: GateContext, o: Options) {
  const readOnly = await permissionFlows(c, o);
  await leadFlows(c, o, readOnly);
  await sharingFlows(c, o);
  await layoutFlows(c, o);
  await opportunityFlows(c, o);
  await campaignFlows(c, o);
  await activityFlows(c, o);
  await emailFlows(c, o);
  await quoteFlows(c, o);
  await metadataFlows(c, o);
  await dailyAllowanceFlow(c, o.passed);
  await productFlows(c, o);
  await searchFlows(c, o);
  await reportsFlows(c, o);
}
