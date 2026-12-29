// Plan 105 acceptance: an External Service through an unmodified JSforce
// connection and the import dry run. One deploy brings a Legacy Named
// Credential that points at a plain HTTP listener of this process, a Swagger
// 2.0 registration and an active autolaunched flow that calls its operation;
// the retrieve gives the document back byte for byte, and a REST invocation
// of the flow calls the listener exactly once (Plan 104's open journey,
// G104-15). The candidate's SALESCOMPEL_CALLOUT_ALLOW opens the listener's
// address (candidate-acceptance-service.ts). Registered as
// external-services/<name> in the oauth group, after the credentials steps.
// Everything runs against the candidate, never Salesforce.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import { externalServiceSteps } from "./candidate-acceptance-contract-plan105.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { CALLOUT_LISTENER_HOST } from "./candidate-acceptance-service.ts";
import {
  dryRun,
  type DeployOutcome,
  type DryRunOutput,
} from "./candidate-credentials-steps.ts";
import {
  checkCalls,
  checkDryRun,
  checkInvocation,
  checkRetrieved,
  checkView,
  deployMembers,
  dryRunZip,
  serviceFiles,
  serviceRun,
  startListener,
  type Seen,
  type ServiceRun,
} from "./candidate-external-services-support.ts";
import { removeRunFlow } from "./candidate-flow-run-steps.ts";
import { deployAndWait, destroy, list } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployZip, type Members } from "./metadata-zip.ts";

export { externalServiceSteps };

const API = "/services/data/v65.0";

type Row = Record<string, any>;

/** The calls the steps make; the unit tests pass a fake. */
export interface ServiceClient {
  deploy(zip: Buffer): Promise<DeployOutcome>;
  /** The Setup detail of a registration (candidate/externalServices). */
  view(name: string): Promise<Row>;
  flowActive(flow: string): Promise<boolean>;
  retrieve(types: Members): Promise<Buffer>;
  /** The flow's REST action; its result entries. */
  invoke(flow: string, inputs: Row[]): Promise<Row[]>;
  dryRun(metadata: Buffer): Promise<DryRunOutput>;
  destroy(types: Members): Promise<void>;
}

/** What the listener has received so far. */
export interface CallLog {
  seen(): Seen[];
}

const componentId = (s: Row) => `${s.componentType}/${s.fullName}`;

/**
 * The four steps, then the cleanup, which also runs when a step failed.
 * endpoint is the listener's URL, calls what it has received.
 */
export async function serviceJourney(
  client: ServiceClient,
  r: ServiceRun,
  endpoint: string,
  calls: CallLog,
  passed: (step: string) => void,
) {
  const members = deployMembers(r);
  const cleanup = () => client.destroy(members);
  await withReportCleanup(async () => {
    // external-services/deploy: the credential, the registration and the
    // flow in one bundle; the flow compiles against the registration.
    const bundle = deployZip(members, serviceFiles(r, endpoint));
    const result = await client.deploy(bundle);
    const why = result.details?.componentFailures ?? result.errorMessage;
    assert.equal(result.success, true, "deploy: " + JSON.stringify(why));
    const successes = result.details?.componentSuccesses as Row[] | undefined;
    const applied = list(successes).map(componentId);
    for (const [type, names] of Object.entries(members))
      for (const name of names)
        assert.ok(applied.includes(`${type}/${name}`), "deployed: " + name);
    checkView(await client.view(r.service), r);
    assert.equal(await client.flowActive(r.flow), true, "the flow is active");
    passed("deploy");

    // external-services/retrieve: the document as deployed, byte for byte.
    const types = { ExternalServiceRegistration: [r.service] };
    checkRetrieved(await client.retrieve(types), r);
    passed("retrieve");

    // external-services/flow-callout: one interview, one call.
    assert.deepEqual(calls.seen(), [], "no call before the flow runs");
    checkInvocation(await client.invoke(r.flow, [{ replyId: r.replyId }]), r);
    checkCalls(calls.seen(), r);
    passed("flow-callout");

    // external-services/dry-run: the D105-05 codes, quoting no value.
    const dry = await client.dryRun(dryRunZip(r));
    const output = [dry.report, dry.other].join("\n");
    assert.equal(output.includes(r.marker), false, "dry run quotes a value");
    assert.equal(dry.exit, 2, `dry run exit ${dry.exit}: ${dry.note}`);
    checkDryRun(JSON.parse(dry.report), r);
    passed("dry-run");
  }, cleanup);
}

type Thrown = { errorCode?: string; message?: string; data?: unknown };

/**
 * The status codes of a refused flow invocation. JSforce throws on HTTP 400
 * with the body as its message (one entry) or its data (several); only the
 * codes are kept, never a message.
 */
export function refusalCodes(e: unknown): string {
  const error = (e ?? {}) as Thrown;
  let entries: unknown = error.data;
  if (error.errorCode === "ERROR_HTTP_400") {
    try {
      entries = JSON.parse(error.message ?? "");
    } catch {}
  }
  const rows: Row[] = Array.isArray(entries) ? entries : [];
  const errors: Row[] = rows.flatMap((x) => x?.errors ?? []);
  const codes = errors.map((y) => y?.statusCode);
  return [error.errorCode, ...codes].filter(Boolean).join(" ") || "failed";
}

const viewPath = (name: string) =>
  `${API}/candidate/externalServices/${encodeURIComponent(name)}`;

/** The steps' calls through the admin's unmodified JSforce connection. */
function jsforceClient(c: GateContext, conn: Connection): ServiceClient {
  return {
    deploy: (zip) => deployAndWait(conn, zip),
    view: (name) => conn.request<Row>(viewPath(name)),
    async flowActive(flow) {
      const view = await conn.query<Row>(
        `SELECT IsActive FROM FlowDefinitionView WHERE ApiName = '${flow}'`,
      );
      return view.records.length === 1 && view.records[0]!.IsActive === true;
    },
    async retrieve(types) {
      const unpackaged = {
        types: Object.entries(types).map(([name, members]) => ({
          name,
          members,
        })),
        version: "65.0",
      };
      const result = await conn.metadata
        .retrieve({ unpackaged: unpackaged as any })
        .complete();
      assert.equal(result.success, true, "retrieve succeeds");
      return Buffer.from((result as Row).zipFile, "base64");
    },
    async invoke(flow, inputs) {
      const path = `${API}/actions/custom/flow/${flow}`;
      try {
        return await conn.requestPost<Row[]>(path, { inputs });
      } catch (e) {
        assert.fail("the flow invocation was refused: " + refusalCodes(e));
      }
    },
    dryRun: (metadata) => dryRun(c, metadata),
    async destroy(types) {
      // An active flow is deactivated before it is deleted; the rest go in
      // one destructive deploy, registrations before credentials.
      for (const flow of types.Flow ?? []) await removeRunFlow(conn, flow);
      const rest = Object.entries(types).filter(([type]) => type !== "Flow");
      await destroy(conn, Object.fromEntries(rest));
    },
  };
}

export async function externalServiceFlows(
  c: GateContext,
  o: { admin: Connection; passed: Passed },
) {
  const conn = o.admin;
  assert.ok(conn.accessToken, "admin access token");
  const run = serviceRun(c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12));
  const listener = await startListener(CALLOUT_LISTENER_HOST);
  try {
    await serviceJourney(
      jsforceClient(c, conn),
      run,
      listener.url,
      listener,
      (step) => o.passed(step, "external-services"),
    );
  } finally {
    await listener.close();
  }
}
