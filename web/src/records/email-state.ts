import { describe } from './metadata.ts';
import { api, ApiError } from '../api.ts';
import { onSessionEnded } from '../session.ts';

export interface EmailSettings { enabled: boolean; sendEmail: boolean }
export interface EmailForm {
  to: string; cc: string; bcc: string; subject: string; body: string;
  recipientId?: string; relatedRecordId?: string;
  /** An email template to merge at send; the subject and body are then not sent. */
  templateId?: string;
  /** ContentVersion IDs to attach. */
  attachmentIds?: string[];
}
interface ActionResult { isSuccess: boolean; errors: { statusCode?: string; message?: string }[] | null }

let settings: Promise<EmailSettings> | undefined;
export function resetEmailSettings() { settings = undefined; }
onSessionEnded(resetEmailSettings);
/** Whether the server sends email and this user may send it; cached until sign-out or an access change. */
export function loadEmailSettings(): Promise<EmailSettings> {
  settings ??= api<EmailSettings>('candidate/email/settings').catch(e => { settings = undefined; throw e; });
  return settings;
}
export const emailAllowed = (s: EmailSettings | null | undefined) => !!s?.enabled && !!s.sendEmail;

/** Contact and Lead pages email the person; other records relate the email to themselves. */
export function emailDefaults(object: string, record: { Id?: string; Email?: string; PersonContactId?: string }): { to: string; recipientId?: string; relatedRecordId?: string } {
  const id = record.Id ?? '';
  if (object === 'Account' && record.PersonContactId)
    return { to: record.Email ?? '', recipientId: record.PersonContactId, relatedRecordId: id };
  return object === 'Contact' || object === 'Lead'
    ? { to: record.Email ?? '', recipientId: id }
    : { to: '', relatedRecordId: id };
}

/** Sends one logged email; a refusal throws an ApiError carrying the server's message. */
export async function sendEmail(form: EmailForm): Promise<void> {
  const input = {
    emailAddresses: form.to, ccRecipientAddressList: form.cc, bccRecipientAddressList: form.bcc,
    ...(form.templateId ? { emailTemplateId: form.templateId } : { emailSubject: form.subject, emailBody: form.body }),
    logEmailOnSend: true,
    ...(form.recipientId ? { recipientId: form.recipientId } : {}),
    ...(form.relatedRecordId ? { relatedRecordId: form.relatedRecordId } : {}),
    ...(form.attachmentIds?.length ? { attachmentIdCollection: [...form.attachmentIds] } : {}),
  };
  const [result] = await api<ActionResult[]>('actions/standard/emailSimple', 'POST', { inputs: [input] });
  if (result?.isSuccess) return;
  const first = result?.errors?.[0];
  const error = new ApiError(200, first?.statusCode ?? 'REQUEST_FAILED');
  if (first?.message) error.message = first.message;
  throw error;
}

interface Recipient { Id: string; Name: string; Email: string; IsPersonAccount?: boolean }
export async function contactRecipients(): Promise<Recipient[]> {
  const fields = (await describe('Contact')).fields;
  if (!fields.some(f => f.name === 'Email')) return [];
  const flag = fields.some(f => f.name === 'IsPersonAccount') ? ',IsPersonAccount' : '';
  const query = `SELECT Id,Name,Email${flag} FROM Contact WHERE Email != null ORDER BY Name LIMIT 200`;
  return (await api<{ records: Recipient[] }>('query?q=' + encodeURIComponent(query))).records;
}

export function showContactPicker(object: string, personContactId?: string) {
  return object === 'Account' && !!personContactId;
}
