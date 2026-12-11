import { test } from "node:test";
import assert from "node:assert/strict";
import { goFailures } from "../src/candidate-acceptance-go-failures.ts";

const ev = (o: Record<string, string>) => JSON.stringify(o);

test("failed Go tests print package, name and masked assertion lines", () => {
  const stream = [
    ev({ Action: "run", Package: "p/a", Test: "TestOK" }),
    ev({ Action: "pass", Package: "p/a", Test: "TestOK" }),
    ev({ Action: "run", Package: "p/b", Test: "TestBad/sub" }),
    ev({
      Action: "output",
      Package: "p/b",
      Test: "TestBad/sub",
      Output: "    bad_test.go:12: got 0 want 1 for 001000000000001AAA\n",
    }),
    ev({
      Action: "output",
      Package: "p/b",
      Test: "TestBad/sub",
      Output: "connecting to postgres://u:secret@host/db\n",
    }),
    ev({ Action: "fail", Package: "p/b", Test: "TestBad/sub" }),
    ev({ Action: "fail", Package: "p/b", Test: "TestBad" }),
    ev({ Action: "fail", Package: "p/b" }),
    "not json",
  ].join("\n");
  assert.deepEqual(goFailures(stream), [
    "Go test failed: p/b TestBad/sub — bad_test.go:12: got 0 want 1 for <id>",
    "Go test failed: p/b TestBad",
  ]);
});

test("a passing stream prints nothing", () => {
  assert.deepEqual(
    goFailures(ev({ Action: "pass", Package: "p/a", Test: "TestOK" })),
    [],
  );
});
