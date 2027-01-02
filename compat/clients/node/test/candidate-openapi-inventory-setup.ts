// The setup plans' operations, by plan: Plan 73 workflow rules, Plan 76 Lead
// assignment rules, Plan 75 approval processes, Plan 82 territories, Plan 80
// email deliverability, Plan 104 Named and External Credentials, Plan 105
// External Services, Plan 98 outbound messages.
import {
  plan98Expected,
  plan98Sources,
} from "./candidate-openapi-inventory-plan98.ts";
import {
  plan104Expected,
  plan104Sources,
} from "./candidate-openapi-inventory-plan104.ts";
import {
  plan105Expected,
  plan105Sources,
} from "./candidate-openapi-inventory-plan105.ts";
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
  ...plan104Expected,
  ...plan105Expected,
  ...plan98Expected,
];
export const setupSources: Record<string, string> = {
  ...plan73Sources,
  ...plan76Sources,
  ...plan82Sources,
  ...plan75Sources,
  ...plan80Sources,
  ...plan104Sources,
  ...plan105Sources,
  ...plan98Sources,
};
