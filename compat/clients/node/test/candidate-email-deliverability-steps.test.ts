import assert from "node:assert/strict";
import test from "node:test";
import {
  checkListEmail,
  deliveryReport,
  emailDeliverabilitySteps,
  isReturnAddress,
  settled,
  waitFor,
  withAccessLevel,
  type ListEmailDetail,
  type ListRecipient,
} from "../src/candidate-email-deliverability-steps.ts";
import { ACCEPTANCE_BOUNCE_ADDRESS } from "../src/pop3-stub.ts";

// A return address as D80-08 forms it: 12 hex digits, then 26 base32
// characters whose last one carries no spare bits.
const TOKENED =
  "bounces+0123456789ababcdefghijklmnopqrstuvwxya@acceptance.example.com";
const ADA = "ada@example.com";

test("the step names are the contract's, in run order", () => {
  assert.deepEqual(emailDeliverabilitySteps, [
    "email-deliverability/level",
    "email-deliverability/bounce",
    "list-email/send",
  ]);
});

test("only a tokened address below the run's base is a return address", () => {
  assert.equal(ACCEPTANCE_BOUNCE_ADDRESS, "bounces@acceptance.example.com");
  assert.equal(isReturnAddress(TOKENED), true);
  assert.equal(isReturnAddress(TOKENED.toUpperCase()), true, "any case");
  assert.equal(isReturnAddress(ACCEPTANCE_BOUNCE_ADDRESS), false);
  assert.equal(isReturnAddress("sender@example.com"), false);
  assert.equal(isReturnAddress(TOKENED.replace("xya@", "xyb@")), false);
  assert.equal(isReturnAddress(TOKENED.replace("bounces+", "other+")), false);
  assert.equal(
    isReturnAddress(TOKENED.replace("example.com", "example.org")),
    false,
  );
});

/** The header block and the parts of a report, split as a reader does. */
function parts(report: string) {
  const at = report.indexOf("\r\n\r\n");
  const header = report.slice(0, at);
  const boundary = /boundary="([^"]+)"/.exec(header)?.[1];
  assert.ok(boundary, "a boundary");
  const body = report.slice(at + 4);
  const pieces = body.split(`\r\n--${boundary}`);
  assert.equal(pieces.at(-1), "--\r\n", "the closing delimiter ends it");
  return { header, pieces: pieces.slice(1, -1).map((p) => p.slice(2)) };
}

test("a delivery report carries what the candidate's parser reads", () => {
  const report = deliveryReport({
    returnPath: TOKENED,
    recipient: ADA,
    id: "r1",
    date: new Date(Date.UTC(2026, 11, 21, 10)),
  });
  assert.doesNotMatch(report, /[^\r]\n/, "every line ends in CRLF");
  const { header, pieces } = parts(report);
  // The outer header: the return address in To and Delivered-To, and a
  // multipart/report of report-type delivery-status (D80-10).
  const lines = header.split("\r\n");
  assert.ok(lines.includes(`To: <${TOKENED}>`), "To");
  assert.ok(lines.includes(`Delivered-To: ${TOKENED}`), "Delivered-To");
  assert.ok(lines.includes("Date: Mon, 21 Dec 2026 10:00:00 GMT"), "Date");
  assert.match(
    header,
    /^Content-Type: multipart\/report; report-type=delivery-status;\r\n\tboundary="/m,
  );
  assert.equal(pieces.length, 2);
  assert.match(pieces[0]!, /^Content-Type: text\/plain/);
  // The status part: a group about the message, a blank line, then the
  // recipient's group with the failed action and the 5.1.1 status.
  const at = pieces[1]!.indexOf("\r\n\r\n");
  assert.equal(
    pieces[1]!.slice(0, at),
    "Content-Type: message/delivery-status",
  );
  const groups = pieces[1]!.slice(at + 4).split("\r\n\r\n");
  assert.equal(groups.length, 2, "two groups");
  assert.equal(groups[0], "Reporting-MTA: dns; relay.example.com");
  assert.deepEqual(groups[1]!.trimEnd().split("\r\n"), [
    `Final-Recipient: rfc822; ${ADA}`,
    "Action: failed",
    "Status: 5.1.1",
    "Diagnostic-Code: smtp; 550 5.1.1 no such user here",
  ]);
});

test("a delivery report takes another status and diagnostic", () => {
  const report = deliveryReport({
    returnPath: TOKENED,
    recipient: ADA,
    id: "r2",
    status: "4.2.2",
    diagnostic: "452 mailbox full",
  });
  assert.match(report, /^Status: 4\.2\.2\r$/m);
  assert.match(report, /^Diagnostic-Code: smtp; 452 mailbox full\r$/m);
  const other = deliveryReport({
    returnPath: TOKENED,
    recipient: ADA,
    id: "r3",
  });
  assert.notEqual(parts(report).header, parts(other).header, "its own id");
});

test("the level goes back to all after the work", async () => {
  const calls: string[] = [];
  const put = async (level: string) => {
    calls.push(level);
  };
  assert.equal(await withAccessLevel(put, "system", async () => 7), 7);
  assert.deepEqual(calls, ["system", "all"]);
});

test("the level goes back to all when the check throws", async () => {
  const calls: string[] = [];
  const put = async (level: string) => {
    calls.push(level);
  };
  await assert.rejects(
    withAccessLevel(put, "system", async () => {
      throw new Error("the check failed");
    }),
    /the check failed/,
  );
  assert.deepEqual(calls, ["system", "all"]);
});

test("the level goes back to all when lowering it fails", async () => {
  const calls: string[] = [];
  const put = async (level: string) => {
    calls.push(level);
    if (level === "system") throw new Error("refused");
  };
  let ran = false;
  await assert.rejects(
    withAccessLevel(put, "system", async () => {
      ran = true;
    }),
    /refused/,
  );
  assert.equal(ran, false);
  assert.deepEqual(calls, ["system", "all"]);
});

const SENT = ["003000000000001AAA", "003000000000002AAA", "003000000000003AAA"];
const OUT = "003000000000004AAA";

function detail(change: Partial<ListEmailDetail> = {}): ListEmailDetail {
  return {
    id: "0XB000000000001AAA",
    status: "Sent",
    total: 4,
    pending: 0,
    queued: 0,
    sent: 3,
    failed: 0,
    skipped: 1,
    unknown: 0,
    recipients: [
      ...SENT.map((id) => ({ id, status: "sent", reason: null })),
      { id: OUT, status: "skipped", reason: "opted-out" },
    ],
    ...change,
  };
}

test("three sent and one opted out pass the list email check", () => {
  checkListEmail(detail(), SENT, OUT);
  // Recipients in another order and 15-character IDs count the same.
  const d = detail();
  const short = (r: ListRecipient) => ({ ...r, id: r.id.slice(0, 15) });
  d.recipients = [...d.recipients].reverse().map(short);
  checkListEmail(d, SENT, OUT);
  assert.equal(settled(d), true);
});

test("two sent do not pass the list email check", () => {
  const twoSent = detail({ sent: 2, failed: 1 });
  twoSent.recipients[2] = { id: SENT[2]!, status: "failed", reason: "error" };
  assert.throws(() => checkListEmail(twoSent, SENT, OUT));
  const counted = detail({ sent: 2, unknown: 1 });
  assert.throws(() => checkListEmail(counted, SENT, OUT), "counts alone");
  const running = detail({ status: "Running", pending: 1, sent: 2 });
  assert.equal(settled(running), false);
  assert.throws(() => checkListEmail(running, SENT, OUT));
  const wrongReason = detail();
  wrongReason.recipients[3] = { id: OUT, status: "skipped", reason: "bounced" };
  assert.throws(() => checkListEmail(wrongReason, SENT, OUT));
});

test("waitFor returns the first value and gives up only after its deadline", async () => {
  let reads = 0;
  const value = await waitFor(
    async () => (++reads < 3 ? undefined : "ready"),
    60_000,
    "a value",
    1,
  );
  assert.equal(value, "ready");
  assert.equal(reads, 3);
  await assert.rejects(
    waitFor(async () => undefined, 0, "nothing", 1),
    /gave up waiting for nothing/,
  );
});
