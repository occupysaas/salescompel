export interface Language {
  code: string;
  bcp47: string;
  direction: string;
  fallback: string | null;
}
export function matchLanguage(languages: Language[], code: string): Language | undefined {
  if (!code) return undefined;
  const tag = code.replaceAll("_", "-").toLowerCase();
  const exact = languages.find(l => l.code.toLowerCase() === code.toLowerCase() || l.bcp47.toLowerCase() === tag);
  if (exact) return exact;
  const base = tag.split("-")[0];
  return languages.find(l => l.bcp47.split("-")[0] === base || l.code === base);
}

export function resolveLanguage(languages: Language[], code: string): Language {
  const lang =
    matchLanguage(languages, code) ??
    languages.find((l) => l.code === "en_US");
  if (!lang) throw new Error("English fallback missing");
  return lang;
}
export function translate(
  messages: Record<string, string>,
  fallback: Record<string, string>,
  key: string,
): string {
  return messages[key] ?? fallback[key] ?? key;
}

export function latestLocaleLoader<T>(
  load: (code: string) => Promise<T>,
  commit: (value: T) => void,
): (code: string) => Promise<void> {
  let sequence = 0;
  return async (code: string) => {
    const ticket = ++sequence;
    const value = await load(code);
    if (ticket === sequence) commit(value);
  };
}
