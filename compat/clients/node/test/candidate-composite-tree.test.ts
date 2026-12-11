import test from "node:test";
import { context } from "../src/candidate-composite-acceptance-support.ts";
import { rawTrees } from "../src/candidate-composite-tree.ts";

test(
  "candidate/composite/tree",
  { skip: process.env.RUN_CANDIDATE !== "1" },
  async () => {
    await rawTrees(context());
  },
);
