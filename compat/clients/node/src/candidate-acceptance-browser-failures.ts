// Sanitized browser failure lines for the public CI log. The full Playwright
// report stays in the private diagnostics; this keeps only where a test
// failed and the first line of why, with identifiers, addresses and
// secrets-like values masked.
type Result = {
  status?: string;
  error?: { message?: string; location?: { file?: string; line?: number } };
};
type Case = { status?: string; results?: Result[] };
type Spec = { title: string; file?: string; line?: number; tests?: Case[] };
type Suite = { specs?: Spec[]; suites?: Suite[] };

const ansi = /\u001b\[[0-9;]*m/g;

export function sanitizeFailureText(text: string): string {
  return text
    .replace(ansi, "")
    .replace(/https?:\/\/\S+/g, "<url>")
    .replace(/[\w.+-]+@[\w-]+(\.[\w-]+)+/g, "<email>")
    .replace(/\b(Bearer|token|sid|password)\b\S*\s*\S+/gi, "$1 <redacted>")
    .replace(/\b[A-Za-z0-9]{15}(?:[A-Za-z0-9]{3})?\b/g, (m) =>
      /[0-9]/.test(m) && /[A-Za-z]/.test(m) ? "<id>" : m,
    )
    .replace(/\b[0-9a-f]{24,}\b/gi, "<hex>")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, 500);
}

export function playwrightFailures(text: string): string[] {
  let report: { suites?: Suite[] };
  try {
    report = JSON.parse(text);
  } catch {
    return [];
  }
  const lines: string[] = [];
  const visit = (suite: Suite) => {
    for (const spec of suite.specs ?? [])
      for (const t of spec.tests ?? []) {
        if (t.status === "expected" || t.status === "skipped") continue;
        const failed = (t.results ?? []).find((r) => r.status !== "passed");
        // The first lines name the assertion, the locator and expected/received.
        const first = (failed?.error?.message ?? "")
          .split("\n")
          .filter((l) => l.replace(ansi, "").trim())
          .slice(0, 4)
          .join(" | ");
        const at = failed?.error?.location;
        const where = at?.file
          ? ` (${at.file.split("/").pop()}:${at.line ?? 0})`
          : spec.file
            ? ` (${spec.file}:${spec.line ?? 0})`
            : "";
        lines.push(
          `Browser failure: ${sanitizeFailureText(spec.title)}${where}: ${sanitizeFailureText(first) || "no message"}`,
        );
      }
    for (const sub of suite.suites ?? []) visit(sub);
  };
  (report.suites ?? []).forEach(visit);
  return lines;
}
