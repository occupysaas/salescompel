// Plan 98 acceptance: an outbound message through an unmodified JSforce
// connection and the Setup endpoints. One deploy brings a workflow rule whose
// message goes to a plain HTTP listener of this process; a new record queues a
// delivery, the first answer acknowledges nothing, and the retry does. The
// candidate's SALESCOMPEL_CALLOUT_ALLOW opens the listener's address
// (candidate-acceptance-service.ts). Registered as outbound-messages/<name> in
// the oauth group, after the external service steps. The message is off between
// the two attempts, so the worker can't repeat the first one by itself; only a
// switch that takes longer than the minute a call may last would let it.
// Everything runs against the candidate, never Salesforce.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import { outboundMessageSteps } from "./candidate-acceptance-contract-plan98.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { CALLOUT_LISTENER_HOST } from "./candidate-acceptance-service.ts";
import { bulkHttp, type Row } from "./candidate-bulk-support.ts";
import type { DeployOutcome } from "./candidate-credentials-steps.ts";
import { deployAndWait, destroy } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  WORKFLOW_PATH,
  ackReply,
  checkDeployed,
  checkDetail,
  checkEnvelope,
  checkIdle,
  checkListed,
  checkRetried,
  checkRetrieved,
  checkWaiting,
  checkWsdl,
  messageFile,
  messageRun,
  startListener,
  waitFor,
  type Answer,
  type Exchange,
  type MessageRun,
} from "./candidate-outbound-message-support.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployZip, type Members } from "./metadata-zip.ts";

export { outboundMessageSteps };

const API = "/services/data/v65.0";
export const MESSAGES = API + "/candidate/outboundMessages";
export const DELIVERIES = API + "/candidate/outboundDeliveries";
const WORKFLOW: Members = { Workflow: ["Opportunity"] };

/** The calls the steps make; the unit tests pass a fake. */
export interface MessageClient {
  deploy(zip: Buffer): Promise<DeployOutcome>;
  retrieve(types: Members): Promise<Buffer>;
  destroy(types: Members): Promise<void>;
  /** A request to a Setup endpoint as the admin. */
  http(method: string, path: string, body?: Row): Promise<Answer>;
  /** Creates an Opportunity and returns its ID. */
  create(fields: Row): Promise<string>;
  /** Deletes the Opportunities whose name starts with prefix. */
  removeRecords(prefix: string): Promise<void>;
}

export interface Journey {
  run: MessageRun;
  endpoint: string;
  /** The username the message is sent as. */
  user: string;
  calls: Exchange;
  passed: (step: string) => void;
  /** Between two reads of waitFor; the unit tests don't pause. */
  pause?: (ms: number) => Promise<unknown>;
}

async function read(client: MessageClient, path: string, what: string) {
  const answer = await client.http("GET", path);
  assert.equal(answer.status, 200, "read " + what);
  return answer.json as Row;
}

/** The run's deliveries in one of the two views. */
async function deliveries(
  client: MessageClient,
  view: "waiting" | "failed",
  message: string,
) {
  const page = await read(client, `${DELIVERIES}?state=${view}`, view);
  return (page.items as Row[]).filter((d) => d.messageId === message);
}

async function turn(client: MessageClient, message: string, sending: boolean) {
  const answer = await client.http("PATCH", `${MESSAGES}/${message}`, {
    sending,
  });
  assert.equal(answer.status, 200, "the switch is accepted");
  assert.equal(answer.json.sending, sending, "the switch is stored");
}

/** The six steps, then the cleanup, which also runs when a step failed. */
export async function messageJourney(client: MessageClient, o: Journey) {
  const { run, endpoint, user, calls, passed, pause } = o;
  const file = messageFile(run, endpoint, user);
  const zip = (text: string) => deployZip(WORKFLOW, { [WORKFLOW_PATH]: text });
  const request = (n: number) =>
    waitFor(`request ${n} of the worker`, () => calls.seen()[n - 1], pause);
  let removed = false;
  const remove = async () => {
    // An active rule can't be deleted: it goes inactive first.
    const off = messageFile(run, endpoint, user, false);
    const result = await client.deploy(zip(off));
    assert.equal(result.success, true, "the inactive file deploys");
    await client.destroy(WORKFLOW);
    removed = true;
  };
  // The file goes also when the records can't be deleted: a rule that stays
  // active refuses every later delete of a Workflow file.
  const cleanup = () =>
    withReportCleanup(
      () => client.removeRecords(run.prefix),
      async () => {
        if (!removed) await remove();
      },
    );
  await withReportCleanup(async () => {
    // outbound-messages/deploy: the message is new, so the deploy turns it on
    // (D98-04), and only the plain http endpoint gets a Warning (D98-01).
    checkDeployed(await client.deploy(zip(file)), run);
    const list = await read(client, MESSAGES, "the messages");
    const id = checkListed(list.items as Row[], run, endpoint, user);
    const detail = () => read(client, `${MESSAGES}/${id}`, "the message");
    checkDetail(await detail(), run);
    passed("deploy");

    // outbound-messages/wsdl: what an endpoint is built from.
    const wsdl = await client.http("GET", `${MESSAGES}/${id}/wsdl`);
    const shape = checkWsdl(wsdl, run, endpoint);
    passed("wsdl");

    // outbound-messages/delivered: one record, one POST. NextStep has no
    // value, so the envelope leaves it out. The message goes off while the
    // listener still holds the request.
    assert.equal(calls.seen().length, 0, "no request before the record");
    const deal = {
      Name: run.prefix + " paper & ink",
      CloseDate: "2030-01-01",
      Amount: 1250.5,
    };
    const record = await client.create({ ...deal, StageName: "Prospecting" });
    const values = { ...deal, Id: record, Amount: "1250.5" };
    const want = { path: run.path, message: id, values };
    const first = checkEnvelope(await request(1), shape, want);
    await turn(client, id, false);
    calls.release(ackReply(false));
    const waiting = await waitFor(
      "the outcome of the first attempt",
      async () => {
        const items = await deliveries(client, "waiting", id);
        const done = items.every((d) => d.attempts && d.state === "pending");
        return done ? items : undefined;
      },
      pause,
    );
    const delivery = checkWaiting(waiting, id, record);
    assert.equal(first === delivery, true, "its Id is the delivery's");
    assert.equal(calls.seen().length, 1, "one request before Retry");
    passed("delivered");

    // outbound-messages/retry: due at once, and sent again as soon as the
    // message is on, with the same Id (D98-06). That the worker sends nothing
    // while it is off is tested in internal/outbound: seen from here, a
    // request could still come later.
    const retry = `${DELIVERIES}/${delivery}/retry`;
    checkRetried(await client.http("POST", retry), delivery);
    assert.equal(calls.seen().length, 1, "Retry itself sends nothing");
    await turn(client, id, true);
    const second = checkEnvelope(await request(2), shape, want);
    assert.equal(second === delivery, true, "the same notification Id");
    calls.release(ackReply(true));
    await waitFor(
      "the end of the acknowledged delivery",
      async () => {
        const items = await deliveries(client, "waiting", id);
        return items.length ? undefined : true;
      },
      pause,
    );
    const failed = await deliveries(client, "failed", id);
    assert.equal(failed.length, 0, "the delivery hasn't failed");
    checkIdle(await detail());
    assert.equal(calls.seen().length, 2, "one request per attempt");
    passed("retry");

    // outbound-messages/retrieve: the element as deployed.
    checkRetrieved(await client.retrieve(WORKFLOW), file);
    passed("retrieve");

    // outbound-messages/delete: the message goes with its file.
    await remove();
    const left = await read(client, MESSAGES, "the messages");
    const same = (left.items as Row[]).filter((m) => m.id === id);
    assert.equal(same.length, 0, "the message is no longer listed");
    const gone = await client.http("GET", `${MESSAGES}/${id}`);
    assert.equal(gone.status, 404, "the message's ID is unknown");
    passed("delete");
  }, cleanup);
}

/** The steps' calls as the admin: JSforce, and HTTP for the Setup endpoints. */
function adminClient(c: GateContext, conn: Connection): MessageClient {
  assert.ok(conn.accessToken, "admin access token");
  const http = bulkHttp(c, conn.accessToken);
  return {
    deploy: (zip) => deployAndWait(conn, zip),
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
    async destroy(types) {
      await destroy(conn, types);
    },
    http: (method, path, body) => http(method, path, body),
    async create(fields) {
      const made = await conn.sobject("Opportunity").create(fields);
      assert.ok(made.success && made.id, "the Opportunity is created");
      return made.id;
    },
    async removeRecords(prefix) {
      const rows = await conn.query<Row>(
        `SELECT Id FROM Opportunity WHERE Name LIKE '${prefix}%'`,
      );
      for (const row of rows.records)
        await conn.sobject("Opportunity").destroy(row.Id!);
    },
  };
}

/** The admin's username, which no step prints. */
async function adminUsername(conn: Connection): Promise<string> {
  const id = conn.userInfo?.id;
  assert.ok(id, "the admin's user ID");
  const users = await conn.query<Row>(
    `SELECT Username FROM User WHERE Id = '${id}'`,
  );
  assert.equal(users.records.length, 1, "the admin's user");
  return users.records[0]!.Username as string;
}

export async function outboundMessageFlows(
  c: GateContext,
  o: { admin: Connection; passed: Passed },
) {
  const client = adminClient(c, o.admin);
  const user = await adminUsername(o.admin);
  const run = messageRun(c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12));
  const calls = await startListener(CALLOUT_LISTENER_HOST);
  const passed = (step: string) => o.passed(step, "outbound-messages");
  const endpoint = calls.url + run.path;
  try {
    await messageJourney(client, { run, endpoint, user, calls, passed });
  } finally {
    await calls.close();
  }
}
