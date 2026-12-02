import test from "node:test";
import assert from "node:assert/strict";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
test("application acceptance requires every locale, security check and accessibility page", () => {
  for (const locale of ["en_US", "fr", "de", "pt_BR", "iw"])
    assert.ok(
      requiredCoverage["connected-browser"].includes(
        `application journey ${locale}`,
      ),
    );
  for (const title of [
    "field hidden by field-level security never renders",
    "hidden record matches unknown id",
    "session ends when the user is deactivated",
    "custom object works without a stored layout",
  ])
    assert.ok(requiredCoverage["connected-browser"].includes(title));
  for (const theme of ["light", "dark"])
    for (const language of ["en_US", "iw"])
      for (const page of [
        "home",
        "list",
        "record",
        "form",
        "edit",
        "related",
        "signed-out",
        "not-found",
      ])
        assert.ok(
          requiredCoverage.preview.includes(`${page}: ${theme}, ${language}`),
        );
  assert.ok(
    requiredCoverage.web.includes(
      "navigation.test.ts::custom objects are sorted by plural label and nonqueryable objects stay unavailable",
    ),
  );
  assert.ok(!requiredCoverage.web.some((id) => id.startsWith("preview-store")));
});

test("acceptance database tests serialize packages", async () => {
  const { databaseTestArgs } =
    await import("../src/candidate-acceptance-run.ts");
  const args = databaseTestArgs();
  assert.equal(args[args.indexOf("-p") + 1], "1");
});
