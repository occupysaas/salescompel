// The Setup endpoints of Plans 76 and 82, merged so that the contract test
// lists them once.
import {
  plan76Expected,
  plan76Sources,
} from "./candidate-openapi-inventory-plan76.ts";
import {
  plan82Expected,
  plan82Sources,
} from "./candidate-openapi-inventory-plan82.ts";

export const setupExpected = [...plan76Expected, ...plan82Expected];
export const setupSources: Record<string, string> = {
  ...plan76Sources,
  ...plan82Sources,
};
