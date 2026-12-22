// Plan 80 acceptance: a minimal plain-text POP3 server (RFC 1939) on
// 127.0.0.1 that the candidate polls for delivery reports
// (`SALESCOMPEL_BOUNCE_MAILBOX_URL=pop3://user@127.0.0.1:<port>?tls=none`).
// It knows one user, the commands the candidate's client sends (USER, PASS,
// STAT, UIDL, TOP, RETR, DELE, QUIT) and LIST, NOOP and RSET; anything else,
// STLS included, is answered -ERR. The mailbox is a directory with one file per message, so
// a process other than the one serving it (the OAuth worker) can drop a
// report into it. One session at a time holds the mailbox; DELE takes effect
// only at QUIT (the UPDATE state), and a dropped connection deletes nothing.
import { createServer, type Server, type Socket } from "node:net";
import {
  mkdirSync,
  readdirSync,
  readFileSync,
  renameSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import { join } from "node:path";
import { randomBytes } from "node:crypto";

/** The return address the acceptance run gives the candidate (D80-08). */
export const ACCEPTANCE_BOUNCE_ADDRESS = "bounces@acceptance.example.com";

/** The most bytes of one command line. */
const MAX_LINE = 1024;
const SUFFIX = ".eml";

export interface Pop3Stub {
  /** The SALESCOMPEL_BOUNCE_MAILBOX_URL that reaches this stub. */
  url: string;
  port: number;
  /** The mailbox directory, one file per message. */
  dir: string;
  /** Puts a message into the mailbox; its lines end in CRLF on the wire. */
  add(message: string): void;
  /** The messages still in the mailbox, oldest first. */
  messages(): string[];
  /** How many messages sessions of this stub deleted at QUIT. */
  deleted(): number;
  close(): Promise<void>;
}

/** A message with every line ending in CRLF, the last one included. */
export function crlf(message: string): string {
  const text = message.replace(/\r?\n/g, "\r\n");
  return text.endsWith("\r\n") ? text : text + "\r\n";
}

let dropped = 0;

/**
 * Drops a message into a mailbox directory. The file appears whole (written
 * under another name first), and names sort oldest first.
 */
export function dropPop3Message(dir: string, message: string): void {
  // The sequence keeps the order of two messages dropped by this process in
  // the same millisecond; the random part keeps names of processes apart.
  const sequence = String(++dropped).padStart(9, "0");
  const name = `${String(Date.now()).padStart(15, "0")}-${sequence}-${randomBytes(6).toString("hex")}`;
  const temporary = join(dir, name + ".tmp");
  writeFileSync(temporary, crlf(message), { mode: 0o600 });
  renameSync(temporary, join(dir, name + SUFFIX));
}

/** The names of the messages in dir, oldest first, without their suffix. */
function names(dir: string): string[] {
  return readdirSync(dir)
    .filter((f) => f.endsWith(SUFFIX))
    .sort()
    .map((f) => f.slice(0, -SUFFIX.length));
}

/**
 * The messages in a mailbox directory, oldest first. One that a session
 * deletes while they are read is left out.
 */
export function pop3Messages(dir: string): string[] {
  const out: string[] = [];
  for (const n of names(dir)) {
    try {
      out.push(readFileSync(join(dir, n + SUFFIX), "utf8"));
    } catch {}
  }
  return out;
}

/** The text as a multi-line reply: dot-stuffed (RFC 1939, 3), then ".". */
export function multiline(text: string): string {
  const lines = crlf(text).slice(0, -2).split("\r\n");
  const stuffed = lines.map((l) => (l.startsWith(".") ? "." + l : l));
  return stuffed.join("\r\n") + "\r\n.\r\n";
}

/** The header, the blank line and the first `lines` lines of the body. */
export function topOf(message: string, lines: number): string {
  const text = crlf(message);
  const at = text.indexOf("\r\n\r\n");
  if (at < 0) return text;
  const body = text.slice(at + 4);
  const kept = body === "" ? [] : body.slice(0, -2).split("\r\n");
  const head = kept.slice(0, lines).map((l) => l + "\r\n");
  return text.slice(0, at + 4) + head.join("");
}

/** Starts the stub on 127.0.0.1 with an OS-chosen port, serving dir. */
export async function startPop3Stub(options: {
  user: string;
  password: string;
  dir: string;
}): Promise<Pop3Stub> {
  const { user, password, dir } = options;
  mkdirSync(dir, { recursive: true, mode: 0o700 });
  const sockets = new Set<Socket>();
  const lock = { held: false };
  let removed = 0;
  const server: Server = createServer((socket) => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket));
    socket.on("error", () => socket.destroy());
    session(socket, { user, password, dir }, lock, (n) => {
      removed += n;
    });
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
    url: `pop3://${encodeURIComponent(user)}@127.0.0.1:${port}?tls=none`,
    port,
    dir,
    add: (message) => dropPop3Message(dir, message),
    messages: () => pop3Messages(dir),
    deleted: () => removed,
    close: () =>
      new Promise<void>((resolve) => {
        for (const s of sockets) s.destroy();
        server.close(() => resolve());
      }),
  };
}

interface Entry {
  uid: string;
  text: string;
  deleted: boolean;
}

/** One client connection: AUTHORIZATION, then TRANSACTION, then UPDATE. */
function session(
  socket: Socket,
  box: { user: string; password: string; dir: string },
  lock: { held: boolean },
  removed: (n: number) => void,
) {
  let named = false;
  let entries: Entry[] | null = null; // set while this session holds the box
  let buffer = "";
  const reply = (text: string) => {
    if (!socket.destroyed) socket.write(text);
  };
  const ok = (text = "") => reply(`+OK${text ? " " + text : ""}\r\n`);
  const err = (text: string) => reply(`-ERR ${text}\r\n`);
  const release = () => {
    if (entries) lock.held = false;
    entries = null;
  };
  socket.on("close", release);
  // The message n names, or undefined when there is none or it is deleted.
  const message = (argument: string | undefined) => {
    if (!entries || !argument || !/^[1-9][0-9]{0,8}$/.test(argument))
      return undefined;
    const entry = entries[Number(argument) - 1];
    return entry && !entry.deleted ? entry : undefined;
  };
  const size = (e: Entry) => Buffer.byteLength(e.text);
  const transaction = (verb: string, args: string[]) => {
    const all = entries!;
    switch (verb) {
      case "STAT": {
        const live = all.filter((e) => !e.deleted);
        const octets = live.reduce((n, e) => n + size(e), 0);
        return ok(`${live.length} ${octets}`);
      }
      case "LIST":
      case "UIDL": {
        const value = (e: Entry) => (verb === "LIST" ? size(e) : e.uid);
        if (args[0] !== undefined) {
          const e = message(args[0]);
          return e ? ok(`${args[0]} ${value(e)}`) : err("no such message");
        }
        let lines = "";
        all.forEach((e, i) => {
          if (!e.deleted) lines += `${i + 1} ${value(e)}\r\n`;
        });
        return reply(`+OK\r\n${lines}.\r\n`);
      }
      case "RETR": {
        const e = message(args[0]);
        if (!e) return err("no such message");
        return reply(`+OK ${size(e)} octets\r\n` + multiline(e.text));
      }
      case "TOP": {
        const e = message(args[0]);
        if (!e || !/^[0-9]{1,9}$/.test(args[1] ?? ""))
          return err("no such message");
        return reply("+OK\r\n" + multiline(topOf(e.text, Number(args[1]))));
      }
      case "DELE": {
        const e = message(args[0]);
        if (!e) return err("no such message");
        e.deleted = true;
        return ok("marked");
      }
      case "NOOP":
        return ok();
      case "RSET":
        for (const e of all) e.deleted = false;
        return ok();
      case "QUIT": {
        // UPDATE: only now are the marked messages removed.
        let n = 0;
        for (const e of all.filter((e) => e.deleted)) {
          try {
            unlinkSync(join(box.dir, e.uid + SUFFIX));
            n++;
          } catch {}
        }
        removed(n);
        release();
        ok("bye");
        socket.end();
        return;
      }
    }
    return err("unknown command");
  };
  const command = (line: string) => {
    const [word = "", ...args] = line.split(" ");
    const verb = word.toUpperCase();
    if (entries) return transaction(verb, args);
    switch (verb) {
      case "USER":
        named = args.join(" ") === box.user;
        return named ? ok() : err("unknown user");
      case "PASS": {
        if (!named || args.join(" ") !== box.password) {
          named = false;
          return err("sign-in failed");
        }
        if (lock.held) return err("[IN-USE] the mailbox is locked");
        lock.held = true;
        entries = names(box.dir).map((uid) => ({
          uid,
          text: readFileSync(join(box.dir, uid + SUFFIX), "utf8"),
          deleted: false,
        }));
        return ok("signed in");
      }
      case "QUIT":
        ok("bye");
        socket.end();
        return;
    }
    return err("unknown command");
  };
  socket.setEncoding("utf8");
  socket.on("data", (chunk: string) => {
    buffer += chunk;
    let at: number;
    while ((at = buffer.indexOf("\n")) >= 0) {
      const line = buffer.slice(0, at).replace(/\r$/, "");
      buffer = buffer.slice(at + 1);
      command(line);
    }
    if (buffer.length > MAX_LINE) {
      err("line too long");
      socket.destroy();
    }
  });
  ok("salescompel-acceptance POP3 stub ready");
}
