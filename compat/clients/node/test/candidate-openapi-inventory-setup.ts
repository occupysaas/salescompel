// The setup plans' operations, by plan: Plan 73 workflow rules, Plan 76 Lead
// assignment rules, Plan 75 approval processes, Plan 82 territories, Plan 80
// email deliverability.
import {
  plan73Expected,
  plan73Sources,
} from "./candidate-openapi-inventory-plan73.ts";
import {
  plan82Expected,
  plan82Sources,
} from "./candidate-openapi-inventory-plan82.ts";
import {
  plan75Expected,
  plan75Sources,
} from "./candidate-openapi-inventory-plan75.ts";
import {
  plan76Expected,
  plan76Sources,
} from "./candidate-openapi-inventory-plan76.ts";
import {
  plan80Expected,
  plan80Sources,
} from "./candidate-openapi-inventory-plan80.ts";

export const setupExpected = [
  ...plan76Expected,
  ...plan73Expected,
  ...plan82Expected,
  ...plan75Expected,
  ...plan80Expected,
];
export const setupSources: Record<string, string> = {
  ...plan73Sources,
  ...plan76Sources,
  ...plan82Sources,
  ...plan75Sources,
  ...plan80Sources,
};
