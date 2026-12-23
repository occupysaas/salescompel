// Which operations document the throttle (429) and the failed count or
// session check (503),
// and with which shared response (Plan 48, D48-04, D48-07, D48-08). The rule
// is derived from the path, so a new operation cannot leave them out.
export function limitResponses(path: string): Record<string, string> {
  // SOAP answers with a fault (HTTP 500); discovery and session start check
  // no credential and store nothing.
  if (
    path.startsWith("/services/Soap/") ||
    path === "/.well-known/openid-configuration" ||
    path === "/candidate/session/start"
  )
    return {};
  if (
    path === "/services/oauth2/authorize" ||
    path === "/candidate/session/callback" ||
    path === "/services/authcallback/{name}"
  )
    return { "429": "OAuthTooManyRequestsPage" };
  if (path === "/candidate/session/token")
    return { "429": "SessionTooManyRequests", "503": "SessionUnavailable" };
  if (path.startsWith("/candidate/session/"))
    return { "429": "SessionTooManyRequests" };
  if (path === "/services/oauth2/userinfo" || path.startsWith("/id/"))
    return { "429": "TooManyRequests" };
  if (path.startsWith("/services/oauth2/"))
    return { "429": "OAuthTooManyRequests" };
  // Everything else counts toward DailyApiRequests.
  return { "429": "TooManyRequests", "503": "CountUnavailable" };
}

export function limitPolicy(path: string, responses: Record<string, any>) {
  const want = limitResponses(path);
  for (const status of ["429", "503"]) {
    const name = want[status];
    if (
      responses[status]?.$ref !==
      (name === undefined ? undefined : "#/components/responses/" + name)
    )
      throw 0;
    if (name === undefined && Object.hasOwn(responses, status)) throw 0;
  }
}

// The media type and schema of each throttle answer.
const throttleBodies = {
  TooManyRequests: ["application/json", "Errors"],
  OAuthTooManyRequests: ["application/json", "OAuthError"],
  OAuthTooManyRequestsPage: ["text/html", "OAuthHTML"],
  SessionTooManyRequests: ["application/json", "BrowserSessionError"],
} as const;

// Every throttle answer says how long to wait, and no other response does,
// except the SOAP fault (HTTP 500), which is the throttle's answer there.
export function throttleResponsesPolicy(
  shared: Record<string, any>,
  paths: Record<string, any>,
) {
  for (const [name, [media, schema]] of Object.entries(throttleBodies)) {
    const r = shared[name];
    if (
      r?.headers?.["Retry-After"]?.required !== true ||
      Object.keys(r.content ?? {}).join() !== media ||
      r.content[media].schema?.$ref !== "#/components/schemas/" + schema
    )
      throw 0;
  }
  const waits = (r: any) => Object.hasOwn(r?.headers ?? {}, "Retry-After");
  for (const [name, r] of Object.entries(shared))
    if (waits(r) !== Object.hasOwn(throttleBodies, name)) throw 0;
  for (const [path, item] of Object.entries(paths))
    for (const op of Object.values(item as Record<string, any>))
      for (const [status, r] of Object.entries(op?.responses ?? {}))
        if (
          waits(r) !== (path.startsWith("/services/Soap/") && status === "500")
        )
          throw 0;
}
