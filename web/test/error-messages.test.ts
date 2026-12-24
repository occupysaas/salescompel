import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import {
  errorCodes,
  errorKey,
  isErrorCode,
  knownError,
  unknownCode,
} from "../src/error-messages.ts";

const catalog = async (code: string): Promise<Record<string, string>> =>
  JSON.parse(
    await readFile(
      new URL(`../../locales/messages/${code}.json`, import.meta.url),
      "utf8",
    ),
  );

test("a known code maps to its own catalog key", () => {
  assert.equal(
    errorKey("FIELD_INTEGRITY_EXCEPTION"),
    "error.FIELD_INTEGRITY_EXCEPTION",
  );
  assert.equal(errorKey("REQUEST_FAILED"), "error.REQUEST_FAILED");
  assert.ok(knownError("REQUIRED_FIELD_MISSING"));
});

test("an unknown code falls back to the generic message", () => {
  for (const code of ["SOMETHING_NEW", "", "error.unknown", "x"]) {
    assert.equal(errorKey(code), "error.unknown");
    assert.equal(knownError(code), false);
  }
});

test("a server sentence is not taken for a code", () => {
  assert.ok(isErrorCode("FIELD_INTEGRITY_EXCEPTION"));
  assert.ok(isErrorCode("SOMETHING_NEW"));
  for (const text of [
    "Already a campaign member.",
    "record.editDenied",
    "Invalid report filter",
    "",
  ])
    assert.equal(isErrorCode(text), false, text);
});

test("every code has a sentence in every catalog, and the fallback too", async () => {
  const languages = JSON.parse(
    await readFile(
      new URL("../../locales/languages.json", import.meta.url),
      "utf8",
    ),
  ).languages as { code: string }[];
  assert.ok(languages.length >= 5);
  assert.equal(new Set(errorCodes).size, errorCodes.length);
  for (const { code: language } of languages) {
    const messages = await catalog(language);
    for (const key of ["error.unknown", ...errorCodes.map(errorKey)]) {
      const message = messages[key];
      assert.ok(message && message.trim(), `${language}: ${key}`);
      // A sentence, not the code or a placeholder.
      assert.ok(!/[{}]/.test(message), `${language}: ${key} has a placeholder`);
      assert.ok(!/[A-Z]+_[A-Z_]+/.test(message), `${language}: ${key} shows a code`);
    }
  }
});

test("the catalogs have no error key the app can't show", async () => {
  const english = await catalog("en_US");
  const keys = Object.keys(english).filter((k) => k.startsWith("error."));
  assert.deepEqual(
    keys.sort(),
    ["error.unknown", ...errorCodes.map(errorKey)].sort(),
  );
});

test("only a code the catalogs don't know is shown after the sentence", () => {
  assert.equal(unknownCode("UNKNOWN_EXCEPTION"), "UNKNOWN_EXCEPTION");
  assert.equal(unknownCode("SERVER_ERROR"), "SERVER_ERROR");
  for (const value of ["FIELD_INTEGRITY_EXCEPTION", "Already a campaign member.", "record.editDenied", "", undefined])
    assert.equal(unknownCode(value), undefined, String(value));
});

// D59-03 in modals: a modal that turns a code into its sentence must also pass
// the unknown code, or the dialog shows only "Something went wrong".
test("every modal that maps an error code also shows an unknown code", async () => {
  const { readdir } = await import("node:fs/promises");
  const root = new URL("../src/", import.meta.url);
  const files = (await readdir(root, { recursive: true })).filter((f) => f.endsWith(".vue"));
  let checked = 0;
  for (const file of files) {
    const source = await readFile(new URL(file, root), "utf8");
    if (!source.includes("errorKey(")) continue;
    for (const tag of source.match(/<AppModal\b[^>]*>/g) ?? []) {
      if (!/\s:error="/.test(tag)) continue;
      checked++;
      assert.match(tag, /\s:error-code="/, `${file}: AppModal maps codes without :error-code`);
    }
  }
  assert.ok(checked >= 3, `expected the record form, close-stage and lead-convert modals, saw ${checked}`);
});

test("query, update and email failures have specific translations", () => {
  for (const code of ["INVALID_QUERY_PARAMETER", "MATCH_PRECONDITION_FAILED", "INVALID_ARGUMENT_TYPE", "REQUEST_RUNNING_TOO_LONG", "EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR"]) {
    assert.equal(errorKey(code), "error." + code);
    assert.equal(unknownCode(code), undefined);
  }
});
