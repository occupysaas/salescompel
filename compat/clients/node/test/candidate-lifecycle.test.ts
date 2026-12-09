import assert from "node:assert/strict";
import test from "node:test";
import {
  changeRange,
  failureNote,
  lifecycleSteps,
} from "../src/candidate-lifecycle.ts";
import { dayBefore, usageOf } from "../src/candidate-lifecycle-http.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

test("lifecycle steps are required coverage", () => {
  assert.deepEqual(lifecycleSteps, [
    "records/lifecycle-jsforce",
    "records/lifecycle-simple-salesforce",
    "records/lifecycle-sf-cli",
    "records/limits-and-conditional",
  ]);
  for (const step of lifecycleSteps)
    assert.ok(requiredCoverage.oauth.includes(step));
  for (const locale of ["en_US", "fr", "de", "pt_BR", "iw"])
    assert.ok(
      requiredCoverage["connected-browser"].includes(
        `recycle-bin journey ${locale}`,
      ),
    );
});

test("the change range starts at the later of a day ago and the tenant's first date", () => {
  const now = Date.parse("2026-12-08T12:00:00Z");
  const fresh = changeRange("2026-12-08T11:30:00.000+0000", now);
  assert.equal(fresh.start.toISOString(), "2026-12-08T11:30:00.000Z");
  assert.equal(fresh.end.toISOString(), "2026-12-08T12:01:00.000Z");
  const old = changeRange("2026-01-01T00:00:00.000+0000", now);
  assert.equal(old.start.toISOString(), "2026-12-07T12:00:00.000Z");
  assert.throws(() => changeRange("never", now));
});

test("failure notes hold only the step, the check and a code", () => {
  const error = Object.assign(
    new Error("Account 001SECRETSECRETSECR was named p30-run-js"),
    {
      errorCode: "MATCH_PRECONDITION_FAILED",
      statusCode: 412,
    },
  );
  const note = failureNote(
    "records/lifecycle-jsforce",
    "query-all-finds-both",
    error,
  );
  assert.equal(
    note,
    "Lifecycle records/lifecycle-jsforce check query-all-finds-both: MATCH_PRECONDITION_FAILED 412",
  );
  assert.ok(!note.includes("SECRET") && !note.includes("p30-run"));
  assert.equal(
    failureNote("s", "c", new Error("a value")),
    "Lifecycle s check c: failed",
  );
  assert.equal(
    failureNote("s", "c", { errorCode: "not a code!" }),
    "Lifecycle s check c: failed",
  );
});

test("limit headers and dates parse", () => {
  assert.deepEqual(usageOf("api-usage=12/15000"), { used: 12, max: 15000 });
  assert.equal(usageOf("api-usage=12"), undefined);
  assert.equal(usageOf(null), undefined);
  assert.equal(
    dayBefore("Tue, 08 Dec 2026 12:00:00 GMT"),
    "Mon, 07 Dec 2026 12:00:00 GMT",
  );
});
