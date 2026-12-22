// Whether an email would go to a person's address that bounced (Plan 80, D80-12). Pure: no Vue, no requests.
// The reason is untrusted text from a bounce report; callers show it as text only.

/**
 * A Contact's or Lead's bounced Email, and whether this user may clear the mark. clear is the PATCH body that
 * clears it on the record the page shows (clearBounce when absent).
 */
export interface Bounce { email: string; date: string; reason: string; canClear: boolean; clear?: Readonly<Record<string, null>> }
export interface BounceWarning { address: string; date: string; reason: string; byTemplate: boolean; canConfirm: boolean }

const PEOPLE = ['Contact', 'Lead'];
const nonEmpty = (value: unknown): value is string => typeof value === 'string' && value !== '';

/** The record's bounce, or null when the record isn't a person, has no Email or no bounce date. */
export function bounceOf(object: string, record: Record<string, unknown>, fields: { name: string; updateable: boolean }[]): Bounce | null {
  if (!PEOPLE.includes(object) || !nonEmpty(record.Email) || !nonEmpty(record.EmailBouncedDate)) return null;
  const updateable = (name: string) => fields.some(f => f.name === name && f.updateable);
  return {
    email: record.Email, date: record.EmailBouncedDate,
    reason: typeof record.EmailBouncedReason === 'string' ? record.EmailBouncedReason : '',
    canClear: updateable('EmailBouncedDate') && updateable('EmailBouncedReason'),
  };
}

/**
 * A person account's bounce, read from its person contact (G80-29: the Account mirrors have no field permissions,
 * so most users can't read them). The mark is cleared through the Account, because a person contact takes no
 * direct update; only a user who may update both Account mirrors may clear it.
 */
export function personBounceOf(contact: Record<string, unknown> | null, accountFields: { name: string; updateable: boolean }[]): Bounce | null {
  const bounce = contact ? bounceOf('Contact', contact, []) : null;
  if (!bounce) return null;
  const updateable = (name: string) => accountFields.some(f => f.name === name && f.updateable);
  return { ...bounce, canClear: updateable('PersonEmailBouncedDate') && updateable('PersonEmailBouncedReason'), clear: clearPersonBounce };
}

/** The addresses of an address field: separated by commas or semicolons, compared in lower case. */
export function addresses(text: string): string[] {
  return text.split(/[,;]/).map(a => a.trim()).filter(Boolean).map(a => a.toLowerCase());
}

/**
 * The warning while the bounced address is among the recipients: To, Cc, Bcc, or the record's own Email that a
 * chosen template adds (fixedRecipient). byTemplate says that only the template adds it.
 */
export function bounceWarning(bounce: Bounce | null, recipients: { to: string; cc: string; bcc: string }, fixedRecipient: string): BounceWarning | null {
  if (!bounce) return null;
  const address = bounce.email.toLowerCase();
  const typed = [recipients.to, recipients.cc, recipients.bcc].some(field => addresses(field).includes(address));
  const fixed = fixedRecipient !== '' && fixedRecipient.toLowerCase() === address;
  if (!typed && !fixed) return null;
  return { address: bounce.email, date: bounce.date, reason: bounce.reason, byTemplate: fixed && !typed, canConfirm: bounce.canClear };
}

/** The exact PATCH body that confirms the address: both bounce fields blank. */
export const clearBounce = { EmailBouncedDate: null, EmailBouncedReason: null } as const;

/** The exact PATCH body on a person Account that confirms the address: both Account mirrors blank. */
export const clearPersonBounce = { PersonEmailBouncedDate: null, PersonEmailBouncedReason: null } as const;
