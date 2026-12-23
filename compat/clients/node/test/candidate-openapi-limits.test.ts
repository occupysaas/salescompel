import assert from "node:assert/strict";
import test from "node:test";
import { readFile } from "node:fs/promises";
import { parse } from "yaml";
import {
  loadCandidateOpenAPI,
  validateCandidateOpenAPI,
} from "../src/candidate-openapi-contract.ts";
import { limitResponses } from "../src/candidate-openapi-limits.ts";
import { createCandidateTrafficValidator } from "../src/candidate-openapi-traffic.ts";
import { ROOT } from "../src/versions.ts";

const doc = () => loadCandidateOpenAPI() as Promise<Record<string, any>>;
const urls = async () =>
  new Set<string>(
    parse(
      await readFile(ROOT + "/docs/compat/sources.yaml", "utf8"),
    ).sources.flatMap((s: { id: string; url: string }) => [s.id, s.url]),
  );

const query = "/services/data/v65.0/query";
const token = "/services/oauth2/token";
const discovery = "/.well-known/openid-configuration";

test("the limit responses follow from the path", () => {
  const data = { "429": "TooManyRequests", "503": "CountUnavailable" };
  for (const [path, want] of [
    ["/services/data", data],
    [query, data],
    ["/services/oauth2/userinfo", { "429": "TooManyRequests" }],
    ["/id/{orgId}/{userId}", { "429": "TooManyRequests" }],
    [token, { "429": "OAuthTooManyRequests" }],
    ["/services/oauth2/authorize", { "429": "OAuthTooManyRequestsPage" }],
    ["/candidate/session/callback", { "429": "OAuthTooManyRequestsPage" }],
    ["/services/authcallback/{name}", { "429": "OAuthTooManyRequestsPage" }],
    [
      "/candidate/session/token",
      { "429": "SessionTooManyRequests", "503": "SessionUnavailable" },
    ],
    ["/candidate/session/logout", { "429": "SessionTooManyRequests" }],
    ["/candidate/session/start", {}],
    [discovery, {}],
    ["/services/Soap/u/65.0", {}],
    ["/services/Soap/m/65.0", {}],
  ] as const)
    assert.deepEqual(limitResponses(path), want, path);
});

test("an operation cannot leave out or invent a limit response", async () => {
  const d = await doc();
  const sources = await urls();
  await validateCandidateOpenAPI(d, sources);
  const tooMany = { $ref: "#/components/responses/TooManyRequests" };
  for (const mutate of [
    (x: typeof d) => delete x.paths[query].get.responses["429"],
    (x: typeof d) => delete x.paths[query].get.responses["503"],
    (x: typeof d) => delete x.paths[token].post.responses["429"],
    (x: typeof d) =>
      delete x.paths["/candidate/session/token"].post.responses["429"],
    (x: typeof d) => (x.paths[token].post.responses["429"] = tooMany),
    (x: typeof d) => (x.paths[discovery].get.responses["429"] = tooMany),
    (x: typeof d) =>
      (x.paths[discovery].get.responses["503"] = { description: "inline" }),
    (x: typeof d) =>
      delete x.components.responses.TooManyRequests.headers["Retry-After"],
    (x: typeof d) =>
      (x.components.responses.SessionTooManyRequests.headers[
        "Retry-After"
      ].required = false),
    (x: typeof d) =>
      delete x.paths["/candidate/session/token"].post.responses["503"],
    (x: typeof d) =>
      (x.components.responses.SessionTooManyRequests.content[
        "application/json"
      ].schema.$ref = "#/components/schemas/Errors"),
    (x: typeof d) =>
      (x.components.responses.CountUnavailable.headers = {
        "Retry-After":
          x.components.responses.TooManyRequests.headers["Retry-After"],
      }),
    (x: typeof d) =>
      (x.paths[query].get.responses["200"].headers = {
        "Retry-After":
          x.components.responses.TooManyRequests.headers["Retry-After"],
      }),
    (x: typeof d) =>
      delete x.paths["/services/Soap/u/65.0"].post.responses["500"].headers[
        "Retry-After"
      ],
  ]) {
    const x = structuredClone(d);
    mutate(x);
    await assert.rejects(validateCandidateOpenAPI(x, sources));
  }
  // The session routes are outside the traffic model below.
  assert.ok(
    d.components.schemas.BrowserSessionError.properties.error.enum.includes(
      "temporarily_unavailable",
    ),
  );
});

test("refused exchanges validate as the server answers them", async () => {
  const validator = createCandidateTrafficValidator(await doc());
  const check = async (
    method: string,
    path: string,
    status: number,
    body: unknown,
    request: { contentType: string | null; body?: Uint8Array } = {
      contentType: null,
    },
  ) =>
    (await validator).validate({
      method,
      path,
      request,
      response:
        typeof body === "string"
          ? {
              status,
              contentType: "text/html; charset=utf-8",
              body: Buffer.from(body),
            }
          : {
              status,
              contentType: "application/json",
              body: Buffer.from(JSON.stringify(body)),
            },
    });
  const get = query + "?q=SELECT+Name+FROM+Account";
  const over = [
    {
      errorCode: "REQUEST_LIMIT_EXCEEDED",
      message: "The organization has used up its API requests for today.",
    },
  ];
  const throttled = [
    {
      errorCode: "REQUEST_LIMIT_EXCEEDED",
      message: "Too many requests from this user. Wait and try again.",
    },
  ];
  const uncounted = [
    { errorCode: "SERVER_UNAVAILABLE", message: "Request failed" },
  ];
  const oauth = {
    error: "temporarily_unavailable",
    error_description: "Too many requests. Wait and try again.",
  };
  const form = {
    contentType: "application/x-www-form-urlencoded",
    body: Buffer.from(
      "grant_type=client_credentials&client_id=a&client_secret=b",
    ),
  };
  for (const result of [
    await check("GET", get, 403, over),
    await check("GET", get, 429, throttled),
    await check("GET", get, 503, uncounted),
    await check("GET", "/services/oauth2/userinfo", 429, throttled),
    await check(
      "GET",
      "/id/00D000000000001AAA/005000000000001AAA",
      429,
      throttled,
    ),
    await check("POST", token, 429, oauth, form),
    await check(
      "GET",
      "/services/oauth2/authorize?client_id=a&redirect_uri=b&response_type=code",
      429,
      "<!doctype html><title>Sign in</title>",
    ),
  ]) {
    assert.deepEqual(result.requestIssues, []);
    assert.deepEqual(result.responseIssues, []);
  }
  // Not answers of the server: each shows that the check above can fail.
  assert.deepEqual((await check("GET", get, 429, oauth)).responseIssues, [
    "response-schema",
  ]);
  assert.deepEqual(
    (await check("GET", "/services/oauth2/userinfo", 503, uncounted))
      .responseIssues,
    ["status"],
  );
});
