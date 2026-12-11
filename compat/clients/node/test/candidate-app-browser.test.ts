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
    await import("../src/candidate-acceptance-database.ts");
  const args = databaseTestArgs(["."]);
  assert.equal(args[args.indexOf("-p") + 1], "1");
});

test("application acceptance retains theme, narrow navigation and long-text coverage", () => {
  for (const id of [
    "application starts light when the browser prefers dark",
    "application narrow navigation en_US",
    "application narrow navigation iw",
    "application long text en_US",
    "application long text iw",
    "connected/dynamic-restricted",
  ])
    assert.ok(requiredCoverage["connected-browser"].includes(id), id);
});

test("mocked browser environment excludes live credentials and fixture journals", async () => {
  const { mockedBrowserEnvironment } =
    await import("../src/candidate-acceptance-run.ts");
  const env = {
    PATH: "/bin",
    HOME: "/tmp/example",
    CHROMIUM_PATH: "/bin/chromium",
    CANDIDATE_URL: "https://localhost:58461",
    CANDIDATE_ACCEPTANCE: "1",
    CANDIDATE_TOKEN: "admin",
    CANDIDATE_OTHER_TOKEN: "other",
    CANDIDATE_RESTRICTED_TOKEN: "restricted",
    CANDIDATE_FIXTURE_JOURNAL: "/tmp/journal",
    MIGRATION_DATABASE_URL: "database-credential",
  };
  assert.deepEqual(mockedBrowserEnvironment(env), {
    PATH: env.PATH,
    HOME: env.HOME,
    CHROMIUM_PATH: env.CHROMIUM_PATH,
    CANDIDATE_URL: env.CANDIDATE_URL,
    CANDIDATE_ACCEPTANCE: "1",
  });
  assert.equal(env.CANDIDATE_TOKEN, "admin");
});
