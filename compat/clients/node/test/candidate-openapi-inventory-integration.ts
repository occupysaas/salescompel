// The integration plans' operations, by plan: Plan 91 Bulk API 1.0, Plans 99
// and 100 User Interface API, Plan 101 GraphQL.
import { plan91Expected } from "./candidate-openapi-inventory-plan91.ts";
import {
  plan99Expected,
  plan99Sources,
} from "./candidate-openapi-inventory-plan99.ts";
import {
  plan100Expected,
  plan100Sources,
} from "./candidate-openapi-inventory-plan100.ts";
import { plan101Expected } from "./candidate-openapi-inventory-plan101.ts";

export const integrationExpected = [
  ...plan91Expected,
  ...plan99Expected,
  ...plan100Expected,
  ...plan101Expected,
];
export const integrationSources: Record<string, string> = {
  ...plan99Sources,
  ...plan100Sources,
};
