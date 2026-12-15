// Reads the messages that smtp-sink.ts wrote. Kept apart from the server so
// browser specs can import it without the socket code.
import { readdir, readFile } from "node:fs/promises";
import { join } from "node:path";

/** One delivered message: the envelope and the raw RFC 5322 text. */
export interface SinkMessage {
  from: string;
  to: string[];
  data: string;
}

/** Every message in dir, in delivery order. */
export async function sinkMessages(dir: string): Promise<SinkMessage[]> {
  const names = (await readdir(dir)).filter((f) => f.endsWith(".json")).sort();
  return Promise.all(
    names.map(
      async (f) =>
        JSON.parse(await readFile(join(dir, f), "utf8")) as SinkMessage,
    ),
  );
}

/**
 * Waits until dir holds `count` messages that `match`, and returns them. The
 * deadline is one only a hang reaches; nothing here measures speed.
 */
export async function waitForSinkMessages(
  dir: string,
  match: (m: SinkMessage) => boolean,
  count = 1,
  deadlineMs = 60_000,
): Promise<SinkMessage[]> {
  const until = Date.now() + deadlineMs;
  for (;;) {
    const found = (await sinkMessages(dir)).filter(match);
    if (found.length >= count || Date.now() > until) return found;
    await new Promise((r) => setTimeout(r, 200));
  }
}

/** The value of one header in a message's text (first occurrence). */
export function sinkHeader(m: SinkMessage, name: string): string | undefined {
  const head = m.data.split("\r\n\r\n", 1)[0]!;
  const prefix = name.toLowerCase() + ":";
  const line = head
    .split("\r\n")
    .find((l) => l.toLowerCase().startsWith(prefix));
  return line?.slice(prefix.length).trim();
}
