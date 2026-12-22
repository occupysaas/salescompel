import test from "node:test";
import assert from "node:assert/strict";
import { summary } from "../src/candidate-acceptance-summary.ts";

test("the summary lists group times and the slowest Go tests, slowest first", () => {
  const text = summary(
    [
      {
        group: "lab",
        startedAt: "2026-12-22T10:00:00.000Z",
        finishedAt: "2026-12-22T10:03:30.000Z",
      },
      {
        group: "go-1",
        startedAt: "2026-12-22T10:00:00.000Z",
        finishedAt: "2026-12-22T10:12:00.000Z",
      },
    ],
    [{ "p TestA": 1.25, "p TestB": 90 }, { "q TestC": 30 }],
    2,
  );
  assert.equal(
    text,
    [
      "| Group | Minutes |",
      "| --- | ---: |",
      "| go-1 | 12.0 |",
      "| lab | 3.5 |",
      "",
      "| Slowest Go tests | Seconds |",
      "| --- | ---: |",
      "| p TestB | 90.0 |",
      "| q TestC | 30.0 |",
      "",
    ].join("\n"),
  );
});
