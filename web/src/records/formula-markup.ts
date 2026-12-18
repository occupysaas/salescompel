// Plan 64: a Text formula value written by HYPERLINK or IMAGE (internal/formula/funcs_more.go) is
// markup. The app never inserts it as HTML: it accepts only the two exact shapes the server writes,
// decodes their parts and renders the link or image itself when its URL is safe. Anything else is text.

export type Markup =
  | { kind: 'text'; text: string }
  | { kind: 'link'; href: string; target: string; text: string }
  | { kind: 'image'; src: string; alt: string; height?: string; width?: string };

// One escaped part: html.EscapeString's five entities and no other markup character.
const part = '((?:[^&"<>]|&(?:amp|#39|lt|gt|#34);)*)';
// TEXT of a number, or empty when the formula's height or width is blank.
const number = '(\\d+(?:\\.\\d+)?|)';
const linkShape = new RegExp(`^<a href="${part}" target="${part}">${part}</a>$`);
const imageShape = new RegExp(`^<img src="${part}" alt="${part}"(?: height="${number}")?(?: width="${number}")? border="0"/>$`);
const entities: Record<string, string> = { '&amp;': '&', '&#39;': "'", '&lt;': '<', '&gt;': '>', '&#34;': '"' };
const decode = (s: string) => s.replace(/&(?:amp|#39|lt|gt|#34);/g, e => entities[e]);

// A second decoding a careless consumer might apply: numeric references and the named ones that can
// spell a scheme. A URL must be safe both as it is and decoded once more.
const named: Record<string, string> = { colon: ':', tab: '\t', newline: '\n', sol: '/', bsol: '\\' };
const decodeAgain = (s: string) => s
  .replace(/&#x([0-9a-f]+);?/gi, (_, hex: string) => String.fromCodePoint(Math.min(parseInt(hex, 16), 0x10ffff)))
  .replace(/&#(\d+);?/g, (_, dec: string) => String.fromCodePoint(Math.min(parseInt(dec, 10), 0x10ffff)))
  .replace(/&(colon|tab|newline|sol|bsol);/gi, (_, name: string) => named[name.toLowerCase()]);

function allowed(url: string, schemes: string[], base: string): boolean {
  // The URL parser drops tabs and newlines anywhere and leading control characters and spaces;
  // after that, two slashes of either kind make a protocol-relative URL to another host.
  const trimmed = url.replace(/[\t\n\r]/g, '').replace(/^[\x00-\x20]+/, '');
  if (/^[/\\]{2}/.test(trimmed)) return false;
  try { return schemes.includes(new URL(url, base).protocol); } catch { return false; }
}
const safe = (url: string, schemes: string[], base: string) => allowed(url, schemes, base) && allowed(decodeAgain(url), schemes, base);

const origin = (): string => (globalThis as { location?: { origin?: string } }).location?.origin ?? 'http://localhost';

// A link opens only in one of the four reserved browsing contexts; any other name, or none, is a new tab.
const targets = ['_blank', '_self', '_parent', '_top'];
/** The link target the app uses for a HYPERLINK target: a reserved name in lower case, else _blank. */
export function linkTarget(target?: string): string {
  const name = (target ?? '').toLowerCase();
  return targets.includes(name) ? name : '_blank';
}

/**
 * Whether a field's value may be HYPERLINK or IMAGE markup: only when its formula's top-level call is
 * one of them. A formula that passes another field's text through (Name, IF(…)) is always plain text.
 */
export function markupFormula(formula?: string | null): boolean {
  return /^\s*(HYPERLINK|IMAGE)\s*\(/i.test(formula ?? '');
}

/** Reads a Text formula value: a link, an image or plain text. */
export function parseMarkup(value: string, base = origin()): Markup {
  const a = linkShape.exec(value);
  if (a) {
    const href = decode(a[1]);
    if (safe(href, ['http:', 'https:', 'mailto:'], base)) return { kind: 'link', href, target: linkTarget(decode(a[2])), text: decode(a[3]) };
  }
  const img = imageShape.exec(value);
  if (img) {
    const src = decode(img[1]);
    if (safe(src, ['http:', 'https:'], base)) {
      return { kind: 'image', src, alt: decode(img[2]), ...(img[3] ? { height: img[3] } : {}), ...(img[4] ? { width: img[4] } : {}) };
    }
  }
  return { kind: 'text', text: value };
}
