// Sanitized Go test failure lines for the public CI log. The full `go test
// -json` stream stays in the private diagnostics; this keeps the failed
// test's package and name and its first assertion lines (file:line: message),
// passed through the same masking as browser failures.
import { sanitizeFailureText } from "./candidate-acceptance-browser-failures.ts";

type GoEvent = {
  Action?: string;
  Package?: string;
  Test?: string;
  Output?: string;
};

const assertion = /^\s+[\w.-]+\.go:\d+: /;

export function goFailures(text: string): string[] {
  const output = new Map<string, string[]>();
  const failed: { pkg: string; test: string }[] = [];
  for (const line of text.split("\n")) {
    if (!line.trim()) continue;
    let e: GoEvent;
    try {
      e = JSON.parse(line);
    } catch {
      continue;
    }
    if (!e.Package || !e.Test) continue;
    const key = `${e.Package} ${e.Test}`;
    if (e.Action === "output" && e.Output && assertion.test(e.Output)) {
      const lines = output.get(key) ?? [];
      if (lines.length < 4) lines.push(e.Output);
      output.set(key, lines);
    }
    if (e.Action === "fail") failed.push({ pkg: e.Package, test: e.Test });
  }
  return failed.map(({ pkg, test }) => {
    const why = (output.get(`${pkg} ${test}`) ?? [])
      .map((l) => sanitizeFailureText(l))
      .join(" | ");
    return `Go test failed: ${pkg} ${test}${why ? ` — ${why}` : ""}`;
  });
}
