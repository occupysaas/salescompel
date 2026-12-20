// Plan 79 acceptance helpers that touch no server: the run's names, the
// fixture copied under them, a Classic merge for the expected text, and the
// attachment part of a delivered message.
import { readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { walk } from "./candidate-metadata-support.ts";
import { ROOT } from "./versions.ts";

export const emailTemplateSteps = [
  "email-template/deploy-retrieve",
  "email-template/visibility",
  "email-template/send",
  "email-template/attachments",
  "email-template/fls",
];

export const EMAIL_TEMPLATE_FIXTURE = join(ROOT, "compat/fixtures/plan-79");

/** The fixture's folder and template names, as the fixture writes them. */
export const PLAIN_NAMES = [
  "P79Public",
  "P79Shared",
  "P79Text",
  "P79Html",
  "P79Hidden",
] as const;
export type PlainName = (typeof PLAIN_NAMES)[number];

/**
 * Each fixture name with the run's suffix: letters, digits and single
 * underscores, starting with a letter, so each is a valid developer name.
 */
export function runNames(runId: string): Record<PlainName, string> {
  const suffix = runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  const names = {} as Record<PlainName, string>;
  for (const plain of PLAIN_NAMES) names[plain] = `${plain}_${suffix}`;
  return names;
}

const renamed = (names: Record<PlainName, string>, segment: string) =>
  (names as Record<string, string>)[segment] ?? segment;

/** A member such as F or F/T with each segment renamed. */
export function renameMember(names: Record<PlainName, string>, member: string) {
  return member
    .split("/")
    .map((s) => renamed(names, s))
    .join("/");
}

/**
 * A path below the fixture with each segment renamed: the name part of a file
 * (before its first "." or "-") is renamed, its suffix kept.
 */
export function renamePath(names: Record<PlainName, string>, path: string) {
  return path
    .split("/")
    .map((segment) => {
      const [, base, rest] = /^([A-Za-z0-9_]+)(.*)$/.exec(segment) ?? [];
      return base === undefined ? segment : renamed(names, base) + rest;
    })
    .join("/");
}

/** package.xml with every member renamed; the rest of the bytes kept. */
export function renamePackage(
  names: Record<PlainName, string>,
  xml: string,
): string {
  return xml.replace(
    /<members>([^<]*)<\/members>/g,
    (_, member: string) => `<members>${renameMember(names, member)}</members>`,
  );
}

/**
 * The fixture under the run's names: package.xml, and each file under
 * email/ at its renamed path with the fixture's bytes unchanged (folder and
 * template labels stay as written; only developer names carry the suffix).
 */
export function renamedFixture(
  names: Record<PlainName, string>,
  from = EMAIL_TEMPLATE_FIXTURE,
) {
  const files: Record<string, Buffer> = {};
  for (const path of walk(join(from, "email"))) {
    const rel = relative(from, path).split("\\").join("/");
    files[renamePath(names, rel)] = readFileSync(path);
  }
  const packageXml = renamePackage(
    names,
    readFileSync(join(from, "package.xml"), "utf8"),
  );
  return { packageXml, files };
}

/** A fixture file's text. */
export function fixtureText(path: string, from = EMAIL_TEMPLATE_FIXTURE) {
  return readFileSync(join(from, path), "utf8");
}

/** The <subject> of a template's -meta.xml text. */
export function metaSubject(meta: string) {
  const found = /<subject>([^<]*)<\/subject>/.exec(meta);
  if (!found) throw new Error("the template has no subject");
  return found[1]!;
}

/**
 * The text a Classic template merges to (D79-01): each {!Object.Field} or
 * {!Object.Field, default} becomes values["Object.Field"] (names compared
 * without case), or its default when that is missing or "". One pass: a
 * value is never merged again.
 */
export function mergeClassic(
  text: string,
  values: Record<string, string | null | undefined>,
): string {
  const lower = new Map<string, string>();
  for (const [k, v] of Object.entries(values))
    lower.set(k.toLowerCase(), v ?? "");
  return text.replace(/\{!([^}]*)\}/g, (_, inner: string) => {
    const comma = inner.indexOf(",");
    const name = (comma < 0 ? inner : inner.slice(0, comma)).trim();
    const fallback = comma < 0 ? "" : inner.slice(comma + 1).trim();
    return lower.get(name.toLowerCase()) || fallback;
  });
}

/** A merged subject as sent: line breaks become spaces (D79-04). */
export function mergedSubject(
  subject: string,
  values: Record<string, string | null | undefined>,
) {
  return mergeClassic(subject, values).replace(/\r\n|\r|\n/g, " ");
}

/**
 * The decoded bytes of the part of a multipart message whose
 * Content-Disposition names `filename`, or undefined. Only the top-level
 * multipart/mixed body is read, as the server writes attachments there.
 */
export function attachmentPart(
  data: string,
  filename: string,
): Buffer | undefined {
  const head = data.split("\r\n\r\n", 1)[0]!;
  const boundary = /boundary="?([^";\r\n]+)"?/i.exec(head)?.[1];
  if (!boundary) return undefined;
  const body = data.slice(head.length + 4);
  for (const part of body.split("--" + boundary)) {
    const at = part.indexOf("\r\n\r\n");
    if (at < 0) continue;
    const headers = part.slice(0, at);
    const name = /filename="?([^";\r\n]+)"?/i.exec(headers)?.[1];
    if (name !== filename) continue;
    if (!/content-transfer-encoding:\s*base64/i.test(headers)) return undefined;
    return Buffer.from(part.slice(at + 4).replace(/\s+/g, ""), "base64");
  }
  return undefined;
}
