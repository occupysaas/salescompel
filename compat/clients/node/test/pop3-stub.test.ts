import assert from "node:assert/strict";
import { mkdtempSync, rmSync } from "node:fs";
import { createConnection } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test, { type TestContext } from "node:test";
import {
  crlf,
  multiline,
  startPop3Stub,
  topOf,
  type Pop3Stub,
} from "../src/pop3-stub.ts";

const USER = "bounces";
const PASSWORD = "test-password-only";

const FIRST = "Subject: first\nTo: a@example.com\n\nline one\nline two\n";
const SECOND = "Subject: second\r\n\r\n.hidden dot\r\nlast\r\n";

/** A stub on a fresh directory, closed and removed after the test. */
async function stub(t: TestContext): Promise<Pop3Stub> {
  const dir = mkdtempSync(join(tmpdir(), "pop3-stub-"));
  const s = await startPop3Stub({ user: USER, password: PASSWORD, dir });
  t.after(async () => {
    await s.close();
    rmSync(dir, { recursive: true, force: true });
  });
  return s;
}

/** A raw client: send a command, read one line or a multi-line reply. */
function client(port: number) {
  const socket = createConnection({ host: "127.0.0.1", port });
  socket.setEncoding("utf8");
  let buffer = "";
  let wake: (() => void) | undefined;
  socket.on("data", (chunk: string) => {
    buffer += chunk;
    wake?.();
  });
  const until = async (end: (b: string) => number): Promise<string> => {
    for (;;) {
      const n = end(buffer);
      if (n >= 0) {
        const out = buffer.slice(0, n);
        buffer = buffer.slice(n);
        return out;
      }
      await new Promise<void>((resolve) => (wake = resolve));
    }
  };
  const lineEnd = (b: string) => {
    const at = b.indexOf("\r\n");
    return at < 0 ? -1 : at + 2;
  };
  const line = () => until(lineEnd);
  // An -ERR is one line; a +OK of a multi-line command ends with ".".
  const block = () =>
    until((b) => {
      if (b.startsWith("-ERR")) return lineEnd(b);
      const at = b.indexOf("\r\n.\r\n");
      return at < 0 ? -1 : at + 5;
    });
  const send = (command: string) => socket.write(command + "\r\n");
  return {
    socket,
    line,
    command: (c: string) => (send(c), line()),
    multi: (c: string) => (send(c), block()),
  };
}

async function signedIn(port: number) {
  const c = client(port);
  assert.match(await c.line(), /^\+OK/);
  assert.match(await c.command("USER " + USER), /^\+OK/);
  assert.match(await c.command("PASS " + PASSWORD), /^\+OK/);
  return c;
}

test("the greeting is +OK and only the right user and password sign in", async (t) => {
  const s = await stub(t);
  assert.match(s.url, /^pop3:\/\/bounces@127\.0\.0\.1:\d+\?tls=none$/);
  const c = client(s.port);
  assert.match(await c.line(), /^\+OK /);
  assert.match(await c.command("USER nobody"), /^-ERR /);
  assert.match(await c.command("PASS " + PASSWORD), /^-ERR /);
  assert.match(await c.command("USER " + USER), /^\+OK/);
  assert.match(await c.command("PASS wrong"), /^-ERR /);
  assert.match(await c.command("STAT"), /^-ERR /, "not signed in");
  assert.match(await c.command("USER " + USER), /^\+OK/);
  assert.match(await c.command("PASS " + PASSWORD), /^\+OK/);
  assert.match(await c.command("QUIT"), /^\+OK/);
});

test("STAT, UIDL, TOP and RETR show the messages, dot-stuffed", async (t) => {
  const s = await stub(t);
  s.add(FIRST);
  s.add(SECOND);
  const c = await signedIn(s.port);
  const octets = Buffer.byteLength(crlf(FIRST) + crlf(SECOND));
  assert.equal(await c.command("STAT"), `+OK 2 ${octets}\r\n`);
  const uidl = (await c.multi("UIDL")).split("\r\n");
  assert.equal(uidl[0], "+OK");
  assert.match(uidl[1]!, /^1 [!-~]{1,70}$/);
  assert.match(uidl[2]!, /^2 [!-~]{1,70}$/);
  assert.notEqual(uidl[1]!.slice(2), uidl[2]!.slice(2), "UIDs differ");
  assert.equal(uidl[3], ".");
  assert.equal(
    await c.command("UIDL 2"),
    `+OK 2 ${uidl[2]!.slice(2)}\r\n`,
    "one UID",
  );
  assert.equal(
    await c.multi("TOP 1 0"),
    "+OK\r\nSubject: first\r\nTo: a@example.com\r\n\r\n.\r\n",
  );
  assert.equal(
    await c.multi("TOP 1 1"),
    "+OK\r\nSubject: first\r\nTo: a@example.com\r\n\r\nline one\r\n.\r\n",
  );
  assert.equal(
    await c.multi("RETR 2"),
    `+OK ${Buffer.byteLength(SECOND)} octets\r\n` +
      "Subject: second\r\n\r\n..hidden dot\r\nlast\r\n.\r\n",
  );
  assert.match(await c.multi("RETR 3"), /^-ERR /);
  assert.match(await c.command("XYZZY"), /^-ERR /, "an unknown command");
  assert.match(await c.command("STLS"), /^-ERR /, "no TLS");
  assert.match(await c.command("QUIT"), /^\+OK/);
  assert.equal(s.messages().length, 2, "nothing was deleted");
});

test("DELE takes effect at QUIT only", async (t) => {
  const s = await stub(t);
  s.add(FIRST);
  s.add(SECOND);
  const c = await signedIn(s.port);
  assert.match(await c.command("DELE 1"), /^\+OK/);
  assert.match(await c.multi("RETR 1"), /^-ERR /, "a marked message");
  assert.match(await c.command("STAT"), /^\+OK 1 /);
  assert.equal(s.messages().length, 2, "still there before QUIT");
  assert.match(await c.command("QUIT"), /^\+OK/);
  assert.deepEqual(s.messages(), [crlf(SECOND)]);
  assert.equal(s.deleted(), 1);
});

test("a dropped connection deletes nothing and frees the mailbox", async (t) => {
  const s = await stub(t);
  s.add(FIRST);
  s.add(SECOND);
  const first = await signedIn(s.port);
  assert.match(await first.command("DELE 1"), /^\+OK/);
  // A second session waits for the first: the mailbox is locked.
  const second = client(s.port);
  assert.match(await second.line(), /^\+OK/);
  assert.match(await second.command("USER " + USER), /^\+OK/);
  assert.match(await second.command("PASS " + PASSWORD), /^-ERR \[IN-USE\]/);
  first.socket.destroy();
  // The server frees the lock when it sees the close; only a hang waits long.
  const until = Date.now() + 30_000;
  let reply = "";
  do {
    await new Promise((r) => setTimeout(r, 50));
    assert.match(await second.command("USER " + USER), /^\+OK/);
    reply = await second.command("PASS " + PASSWORD);
  } while (reply.startsWith("-ERR [IN-USE]") && Date.now() < until);
  assert.match(reply, /^\+OK/);
  assert.match(await second.command("STAT"), /^\+OK 2 /);
  assert.match(await second.command("QUIT"), /^\+OK/);
  assert.equal(s.messages().length, 2);
  assert.equal(s.deleted(), 0);
});

test("multi-line replies stuff dots and TOP keeps the header", () => {
  assert.equal(multiline(".a\nb"), "..a\r\nb\r\n.\r\n");
  assert.equal(multiline("."), "..\r\n.\r\n");
  assert.equal(topOf("A: 1\n\nx\ny\n", 1), "A: 1\r\n\r\nx\r\n");
  assert.equal(topOf("A: 1\n\nx\n", 5), "A: 1\r\n\r\nx\r\n");
  assert.equal(crlf("a\r\nb"), "a\r\nb\r\n");
});
