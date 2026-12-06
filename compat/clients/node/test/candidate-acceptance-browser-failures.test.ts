import { test } from "node:test";
import assert from "node:assert/strict";
import {
  playwrightFailures,
  sanitizeFailureText,
} from "../src/candidate-acceptance-browser-failures.ts";

test("failed browser tests print a sanitized location and reason", () => {
  const report = {
    suites: [
      {
        suites: [
          {
            specs: [
              {
                title: "passing",
                file: "a.spec.ts",
                line: 1,
                tests: [
                  { status: "expected", results: [{ status: "passed" }] },
                ],
              },
              {
                title: "campaign journey en_US",
                file: "campaigns.spec.ts",
                line: 7,
                tests: [
                  {
                    status: "unexpected",
                    results: [
                      {
                        status: "failed",
                        error: {
                          message:
                            '\u001b[31mError: expect(locator).toHaveText(expected) failed\u001b[39m\n\nLocator: getByRole(\'link\')\nExpected: "1"\nReceived: "0"\nCall log: https://host.example/r/Campaign/701000000000001AAA',
                          location: {
                            file: "/home/runner/work/web/test/campaigns.spec.ts",
                            line: 42,
                          },
                        },
                      },
                    ],
                  },
                ],
              },
            ],
          },
        ],
      },
    ],
  };
  assert.deepEqual(playwrightFailures(JSON.stringify(report)), [
    'Browser failure: campaign journey en_US (campaigns.spec.ts:42): Error: expect(locator).toHaveText(expected) failed | Locator: getByRole(\'link\') | Expected: "1" | Received: "0"',
  ]);
});

test("sanitizing masks identifiers, addresses and secrets", () => {
  assert.equal(
    sanitizeFailureText(
      "id 701000000000001AAA mail a.b@example.com at https://x.test/y token abc123 run 0123456789abcdef0123456789",
    ),
    "id <id> mail <email> at <url> token <redacted> run <hex>",
  );
  assert.deepEqual(playwrightFailures("not json"), []);
});
