import test from "node:test";
import assert from "node:assert/strict";
import { connect, type Socket } from "node:net";
import { mkdtemp, readdir, rm } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";
import {
  envelopeAddress,
  sinkHeader,
  sinkMessages,
  startSmtpSink,
  waitForSinkMessages,
} from "../src/smtp-sink.ts";

/** A line-reading SMTP client over a real socket. */
async function client(port: number) {
  const socket: Socket = connect(port, "127.0.0.1");
  socket.setEncoding("utf8");
  let buffer = "";
  const waiting: ((line: string) => void)[] = [];
  const lines: string[] = [];
  socket.on("data", (chunk: string) => {
    buffer += chunk;
    let at: number;
    while ((at = buffer.indexOf("\r\n")) >= 0) {
      const line = buffer.slice(0, at);
      buffer = buffer.slice(at + 2);
      const next = waiting.shift();
      if (next) next(line);
      else lines.push(line);
    }
  });
  await new Promise<void>((resolve, reject) => {
    socket.once("connect", resolve);
    socket.once("error", reject);
  });
  const read = () =>
    lines.length
      ? Promise.resolve(lines.shift()!)
      : new Promise<string>((resolve) => waiting.push(resolve));
  const send = async (line: string) => {
    socket.write(line + "\r\n");
    return read();
  };
  return { socket, read, send };
}

test("smtp sink stores each message with its envelope and dot-unstuffed text", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "p52-sink-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const sink = await startSmtpSink(join(dir, "mail"));
  t.after(() => sink.close());
  assert.match(sink.url, /^smtp:\/\/127\.0\.0\.1:\d+\?tls=none$/);
  assert.equal(sink.url, `smtp://127.0.0.1:${sink.port}?tls=none`);
  const c = await client(sink.port);
  assert.match(await c.read(), /^220 /);
  assert.match(await c.send("EHLO localhost"), /^250 /);
  assert.match(await c.send("NOOP"), /^250 /);
  assert.match(await c.send("STARTTLS"), /^502 /);
  assert.match(await c.send("AUTH PLAIN x"), /^502 /);
  assert.match(await c.send("RCPT TO:<early@example.com>"), /^503 /);
  assert.match(await c.send("DATA"), /^503 /);
  assert.match(
    await c.send("MAIL FROM:<sender@example.org> BODY=8BITMIME"),
    /^250 /,
  );
  assert.match(await c.send("MAIL FROM:<again@example.org>"), /^503 /);
  assert.match(await c.send("RCPT TO:<to@example.com>"), /^250 /);
  assert.match(await c.send("rcpt to:<bcc@example.org>"), /^250 /);
  assert.match(await c.send("DATA"), /^354 /);
  c.socket.write(
    "Subject: Hello\r\nTo: to@example.com\r\n\r\n..leading dot\r\nplain\r\n.\r\n",
  );
  assert.match(await c.read(), /^250 /);
  // RSET drops a half-built envelope; the next message needs MAIL again.
  assert.match(await c.send("HELO localhost"), /^250 /);
  assert.match(await c.send("MAIL FROM:<>"), /^250 /);
  assert.match(await c.send("RSET"), /^250 /);
  assert.match(await c.send("RCPT TO:<x@example.com>"), /^503 /);
  assert.match(await c.send("MAIL FROM:<second@example.org>"), /^250 /);
  assert.match(await c.send("RCPT TO:<other@example.com>"), /^250 /);
  assert.match(await c.send("DATA"), /^354 /);
  c.socket.write("Subject: Second\r\n\r\nbody\n.\n");
  assert.match(await c.read(), /^250 /);
  assert.match(await c.send("MAIL FROM:missing-brackets"), /^501 /);
  assert.match(await c.send("QUIT"), /^221 /);
  await new Promise((resolve) => c.socket.once("close", resolve));

  const messages = await sinkMessages(sink.dir);
  assert.deepEqual(messages, [
    {
      from: "sender@example.org",
      to: ["to@example.com", "bcc@example.org"],
      data: "Subject: Hello\r\nTo: to@example.com\r\n\r\n.leading dot\r\nplain\r\n",
    },
    {
      from: "second@example.org",
      to: ["other@example.com"],
      data: "Subject: Second\r\n\r\nbody\r\n",
    },
  ]);
  assert.equal(sinkHeader(messages[0]!, "subject"), "Hello");
  assert.equal(sinkHeader(messages[1]!, "To"), undefined);
  assert.deepEqual(
    (await readdir(sink.dir)).filter((f) => !f.endsWith(".json")),
    [],
  );
  const found = await waitForSinkMessages(
    sink.dir,
    (m) => m.from === "second@example.org",
  );
  assert.equal(found.length, 1);
});

test("smtp sink waits give up with what they found", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "p52-sink-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const sink = await startSmtpSink(dir);
  t.after(() => sink.close());
  assert.deepEqual(await waitForSinkMessages(dir, () => true, 1, 0), []);
});

test("envelope addresses come from the angle brackets", () => {
  assert.equal(envelopeAddress("<a@example.com> SIZE=10"), "a@example.com");
  assert.equal(envelopeAddress(" <>"), "");
  assert.equal(envelopeAddress("a@example.com"), null);
});
