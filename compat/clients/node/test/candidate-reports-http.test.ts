import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import {
  request,
  setCandidateOrigin,
  setValidator,
} from "../src/candidate-oauth-worker-runtime.ts";

test("guarded HTTP sends and validates JSON without changing OAuth form bodies", async () => {
  const seen: { type: string; body: string }[] = [];
  const exchanges: any[] = [];
  const server = createServer(async (req, res) => {
    let body = "";
    for await (const chunk of req) body += chunk;
    seen.push({ type: req.headers["content-type"]!, body });
    res.setHeader("Content-Type", "application/json");
    res.end("{}");
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  try {
    const address = server.address() as { port: number };
    const url = `http://127.0.0.1:${address.port}`;
    setCandidateOrigin(url);
    setValidator({
      validate: (exchange: any) => {
        exchanges.push(exchange);
        return { operationId: "test", requestIssues: [], responseIssues: [] };
      },
    } as any);
    const json = { label: "Pipeline", definition: { object: "Opportunity" } };
    await request(url, "POST", json);
    await request(url, "POST", new URLSearchParams({ grant_type: "password" }));
    assert.deepEqual(seen, [
      { type: "application/json", body: JSON.stringify(json) },
      {
        type: "application/x-www-form-urlencoded",
        body: "grant_type=password",
      },
    ]);
    for (let i = 0; i < seen.length; i++) {
      assert.equal(exchanges[i].request.contentType, seen[i].type);
      assert.equal(exchanges[i].request.body.toString(), seen[i].body);
    }
    await assert.rejects(
      request("http://example.invalid", "POST", json),
      /SOURCE/,
    );
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
});

test("report HTTP wrapper handles JSON success, no-content and API refusals", async () => {
  const { api: reportsRequest } = await import("../src/candidate-reports.ts");
  assert.equal(typeof reportsRequest, "function");
  const server = createServer((req, res) => {
    if (req.method === "PATCH") {
      res.writeHead(204);
      res.end();
      return;
    }
    res.setHeader("Content-Type", "application/json");
    if (req.method === "POST") {
      res.writeHead(201);
      res.end(JSON.stringify({ id: "report" }));
      return;
    }
    res.writeHead(403);
    res.end(
      JSON.stringify([
        { message: "Insufficient access", errorCode: "INSUFFICIENT_ACCESS" },
      ]),
    );
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  try {
    const address = server.address() as { port: number };
    const instanceUrl = `http://127.0.0.1:${address.port}`;
    setCandidateOrigin(instanceUrl);
    const conn = {
      instanceUrl,
      accessToken: "synthetic",
    } as import("jsforce").Connection;
    assert.deepEqual(
      await reportsRequest(conn, "reports", "POST", { label: "Pipeline" }),
      { id: "report" },
    );
    assert.equal(
      await reportsRequest(conn, "reports/report", "PATCH", {
        label: "Updated",
      }),
      undefined,
    );
    await assert.rejects(
      reportsRequest(conn, "reports/private"),
      (e: any) =>
        e.errorCode === "INSUFFICIENT_ACCESS" &&
        e.message === "Insufficient access",
    );
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
});
