// Plan 52 acceptance: a minimal plain-SMTP receiver on 127.0.0.1 that the
// candidate sends to (`SALESCOMPEL_SMTP_URL=smtp://127.0.0.1:<port>?tls=none`).
// It speaks just enough SMTP for one client: EHLO/HELO, MAIL, RCPT, DATA
// (dot-unstuffed), RSET, NOOP and QUIT; anything else is answered 502. Each
// accepted message is written to the directory as one JSON file
// `{from, to[], data}`. It never relays and never offers STARTTLS or AUTH.
import { createServer, type Server, type Socket } from "node:net";
import { mkdir, rename, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { randomBytes } from "node:crypto";
export {
  sinkHeader,
  sinkMessages,
  waitForSinkMessages,
  type SinkMessage,
} from "./smtp-sink-messages.ts";

/** The most bytes one message may hold; larger DATA is refused with 552. */
const MAX_MESSAGE = 10 * 1024 * 1024;
/** The most bytes of one line, command or message text. */
const MAX_LINE = 64 * 1024;

export interface SmtpSink {
  /** The SALESCOMPEL_SMTP_URL that reaches this sink. */
  url: string;
  port: number;
  dir: string;
  close(): Promise<void>;
}

/** Address inside `<…>` of a MAIL FROM or RCPT TO argument; null when absent. */
export function envelopeAddress(argument: string): string | null {
  const m = /^\s*<([^<>]*)>/.exec(argument);
  return m ? m[1]! : null;
}

/** Starts the sink on 127.0.0.1 with an OS-chosen port, writing into dir. */
export async function startSmtpSink(dir: string): Promise<SmtpSink> {
  await mkdir(dir, { recursive: true, mode: 0o700 });
  const sockets = new Set<Socket>();
  let sequence = 0;
  const store = async (from: string, to: string[], data: string) => {
    const name = `${String(++sequence).padStart(6, "0")}-${randomBytes(4).toString("hex")}`;
    const temporary = join(dir, name + ".tmp");
    // Readers list only *.json, so they never see a half-written message.
    await writeFile(temporary, JSON.stringify({ from, to, data }), {
      mode: 0o600,
    });
    await rename(temporary, join(dir, name + ".json"));
  };
  const server: Server = createServer((socket) => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket));
    socket.on("error", () => socket.destroy());
    session(socket, store);
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      server.off("error", reject);
      resolve();
    });
  });
  // The acceptance run closes it; until then it never keeps Node alive.
  server.unref();
  const port = (server.address() as { port: number }).port;
  return {
    url: `smtp://127.0.0.1:${port}?tls=none`,
    port,
    dir,
    close: () =>
      new Promise<void>((resolve) => {
        for (const s of sockets) s.destroy();
        server.close(() => resolve());
      }),
  };
}

type Store = (from: string, to: string[], data: string) => Promise<void>;

/** One client connection: a line-at-a-time state machine. */
function session(socket: Socket, store: Store) {
  let from: string | null = null;
  let to: string[] = [];
  let data: string[] | null = null;
  let size = 0;
  let tooLarge = false;
  let buffer = "";
  let chain = Promise.resolve();
  const reply = (line: string) => {
    if (!socket.destroyed) socket.write(line + "\r\n");
  };
  const reset = () => {
    from = null;
    to = [];
  };
  const command = async (line: string) => {
    if (data) {
      if (line !== ".") {
        // RFC 5321 4.5.2: a leading dot was doubled by the client.
        const text = line.startsWith(".") ? line.slice(1) : line;
        size += text.length + 2;
        if (size > MAX_MESSAGE) tooLarge = true;
        else data.push(text);
        return;
      }
      const lines = data;
      data = null;
      if (tooLarge) reply("552 Message too large");
      else {
        await store(from!, to, lines.join("\r\n") + "\r\n");
        reply("250 OK queued");
      }
      reset();
      return;
    }
    const space = line.indexOf(" ");
    const verb = (space < 0 ? line : line.slice(0, space)).toUpperCase();
    const argument = space < 0 ? "" : line.slice(space + 1);
    switch (verb) {
      case "EHLO":
      case "HELO":
        reset();
        reply("250 salescompel-acceptance-sink");
        return;
      case "MAIL": {
        const m = /^FROM:(.*)$/i.exec(argument);
        const address = m ? envelopeAddress(m[1]!) : null;
        if (address === null) return reply("501 Syntax: MAIL FROM:<address>");
        if (from !== null) return reply("503 Sender already given");
        from = address;
        to = [];
        return reply("250 OK");
      }
      case "RCPT": {
        if (from === null) return reply("503 Need MAIL first");
        const m = /^TO:(.*)$/i.exec(argument);
        const address = m ? envelopeAddress(m[1]!) : null;
        if (!address) return reply("501 Syntax: RCPT TO:<address>");
        to.push(address);
        return reply("250 OK");
      }
      case "DATA":
        if (from === null || to.length === 0)
          return reply("503 Need MAIL and RCPT first");
        data = [];
        size = 0;
        tooLarge = false;
        return reply("354 End data with <CR><LF>.<CR><LF>");
      case "RSET":
        reset();
        return reply("250 OK");
      case "NOOP":
        return reply("250 OK");
      case "QUIT":
        reply("221 Bye");
        socket.end();
        return;
      default:
        return reply("502 Command not implemented");
    }
  };
  socket.setEncoding("utf8");
  socket.on("data", (chunk: string) => {
    buffer += chunk;
    let at: number;
    while ((at = buffer.indexOf("\n")) >= 0) {
      const line = buffer.slice(0, at).replace(/\r$/, "");
      buffer = buffer.slice(at + 1);
      chain = chain
        .then(() => command(line))
        .catch(() => {
          reply("451 Local error");
          socket.destroy();
        });
    }
    if (buffer.length > MAX_LINE) {
      reply("500 Line too long");
      socket.destroy();
    }
  });
  reply("220 salescompel-acceptance-sink ESMTP");
}
