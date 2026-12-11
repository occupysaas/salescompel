import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import {
  errorCodes,
  errorKey,
  isErrorCode,
  knownError,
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
