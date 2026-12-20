import { api, ApiError } from '../api.ts';
import { errorCode } from './errors.ts';
import { loadNotes, type NoteItem } from './notes-state.ts';
import type { Query } from './query-rows.ts';

/** The largest file the dialog uploads: its base64 JSON create must stay under the 1 MiB REST body limit (D79-14). */
export const MAX_UPLOAD_BYTES = (1024 * 1024 - 4 * 1024) * 3 / 4;
/** The send's limits (D79-12), the same as the server's. */
export const MAX_ATTACHMENTS = 10;
export const MAX_TOTAL_BYTES = 25 * 1024 * 1024;

export interface AttachmentItem { id: string; title: string; size: number | null }
/** A message for the live region: a catalog key with a file count or a byte limit, or an error code. */
export interface Notice { key: string; count?: number; bytes?: number; code?: string }
export type Post = (path: string, method: string, data: unknown) => Promise<unknown>;
export interface UploadFile { name: string; size: number; arrayBuffer(): Promise<ArrayBuffer> }

/** Base64 in chunks, so a large file does not overflow the call stack. */
export function toBase64(bytes: Uint8Array): string {
  const chunk = 0x8000;
  let binary = '';
  for (let i = 0; i < bytes.length; i += chunk) binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  return btoa(binary);
}

/** A file's title is its name without the last extension; a name that is only an extension stays whole. */
export function titleOf(name: string): string {
  const dot = name.lastIndexOf('.');
  return dot > 0 ? name.slice(0, dot) : name;
}

const total = (items: AttachmentItem[]) => items.reduce((sum, i) => sum + (i.size ?? 0), 0);
const tooMany: Notice = { key: 'email.tooManyFiles', count: MAX_ATTACHMENTS };
const tooLarge: Notice = { key: 'email.tooLarge', bytes: MAX_TOTAL_BYTES };

/** Why one more file of this size may not join the list; undefined when it may. */
export function addRefusal(items: AttachmentItem[], size: number | null): Notice | undefined {
  if (items.length >= MAX_ATTACHMENTS) return tooMany;
  if (total(items) + (size ?? 0) > MAX_TOTAL_BYTES) return tooLarge;
  return undefined;
}
/** Why a file may not be uploaded; checked before any request. */
export function uploadRefusal(items: AttachmentItem[], size: number): Notice | undefined {
  if (size > MAX_UPLOAD_BYTES) return { key: 'email.fileTooLarge', bytes: MAX_UPLOAD_BYTES };
  return addRefusal(items, size);
}
/** Why the list may not be sent; checked before sending. */
export function listRefusal(items: AttachmentItem[]): Notice | undefined {
  if (items.length > MAX_ATTACHMENTS) return tooMany;
  if (total(items) > MAX_TOTAL_BYTES) return tooLarge;
  return undefined;
}

export function contentVersionInput(name: string, bytes: Uint8Array): { Title: string; PathOnClient: string; VersionData: string } {
  return { Title: titleOf(name), PathOnClient: name, VersionData: toBase64(bytes) };
}

/** Creates a ContentVersion owned by the sender; the file stays even if the email is not sent. */
export async function uploadFile(file: UploadFile, post: Post = api): Promise<AttachmentItem> {
  const bytes = new Uint8Array(await file.arrayBuffer());
  const result = await post('sobjects/ContentVersion', 'POST', contentVersionInput(file.name, bytes)) as { id?: unknown } | undefined;
  const id = typeof result?.id === 'string' ? result.id : '';
  if (!id) throw new ApiError(200, 'REQUEST_FAILED');
  return { id, title: titleOf(file.name), size: file.size };
}

export class AttachmentsState {
  files: NoteItem[] = []; filesLoading = false; filesError = '';
  items: AttachmentItem[] = []; uploading = ''; notice: Notice | null = null;
  private version = 0;
  private query: Query;
  private post: Post;
  constructor(query: Query = api, post: Post = api) { this.query = query; this.post = post; }
  get ids(): string[] { return this.items.map(i => i.id); }
  has(id: string): boolean { return this.items.some(i => i.id === id); }
  /** Starts empty and lists the record's files that have a version to attach; a link (FileType LINK) has no body to send. */
  async open(parentId: string): Promise<void> {
    const version = ++this.version;
    this.items = []; this.files = []; this.uploading = ''; this.notice = null; this.filesError = ''; this.filesLoading = true;
    try {
      const found = await loadNotes(parentId, this.query);
      if (version === this.version) this.files = found.filter(i => i.kind === 'file' && !!i.versionId && i.type !== 'LINK');
    } catch (e) { if (version === this.version) this.filesError = errorCode(e); }
    finally { if (version === this.version) this.filesLoading = false; }
  }
  /** Adds or removes a record file; returns whether it is chosen afterwards. */
  toggle(file: NoteItem, checked: boolean): boolean {
    const id = file.versionId ?? '';
    if (!checked) { this.remove(id); return false; }
    if (!id) return false;
    return this.has(id) || this.add({ id, title: file.title, size: file.size });
  }
  remove(id: string): void { this.items = this.items.filter(i => i.id !== id); this.notice = null; }
  async upload(file: UploadFile): Promise<void> {
    if (this.uploading) return;
    const refused = uploadRefusal(this.items, file.size);
    if (refused) { this.notice = refused; return; }
    const version = this.version;
    this.uploading = file.name; this.notice = null;
    try {
      const item = await uploadFile(file, this.post);
      if (version === this.version) this.add(item);
    } catch (e) { if (version === this.version) this.notice = { key: '', code: errorCode(e) }; }
    finally { if (version === this.version) this.uploading = ''; }
  }
  private add(item: AttachmentItem): boolean {
    const refused = addRefusal(this.items, item.size);
    this.notice = refused ?? null;
    if (!refused) this.items.push(item);
    return !refused;
  }
}
