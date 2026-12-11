import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

const read = async (path: string) =>
  JSON.parse(
    await readFile(new URL(`../../locales/${path}`, import.meta.url), "utf8"),
  );
// The names inside {braces}: a translation must keep exactly the ones en_US has.
const params = (message: string) =>
  [...message.matchAll(/\{\s*([A-Za-z_][\w]*)/g)].map((m) => m[1]!).sort();

test("every translated catalog has exactly the en_US keys and placeholders", async () => {
  const registry = await read("languages.json");
  const english: Record<string, string> = await read("messages/en_US.json");
  const problems: string[] = [];
  for (const language of registry.languages) {
    if (language.code === "en_US") continue;
    assert.equal(language.coverage, "complete", `${language.code}: coverage`);
    const catalog: Record<string, string> = await read(
      `messages/${language.code}.json`,
    );
    const missing = Object.keys(english).filter((key) => !(key in catalog));
    const unknown = Object.keys(catalog).filter((key) => !(key in english));
    if (missing.length)
      problems.push(`${language.code}: missing ${missing.join(", ")}`);
    if (unknown.length)
      problems.push(`${language.code}: unknown ${unknown.join(", ")}`);
    for (const [key, message] of Object.entries(catalog))
      if (
        key in english &&
        params(message).join() !== params(english[key]!).join()
      )
        problems.push(`${language.code}: placeholders differ in ${key}`);
  }
  assert.deepEqual(problems, []);
});
