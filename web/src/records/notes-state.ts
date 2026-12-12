import { api, apiBlob, apiBase, ApiError } from '../api.ts';
import { recordId } from './layout.ts';
import { errorCode } from './record-data.ts';
import { limitCode } from './errors.ts';
import { rows, type Query } from './query-rows.ts';
type Row = Record<string, unknown>;
export interface NoteItem {
  key: string; kind: 'attachment' | 'file' | 'note' | 'classic'; title: string; type: string; size: number | null;
  owner: string; modified: string; path: string; versionId?: string; extension?: string;
}
const str = (v: unknown) => typeof v === 'string' ? v : '';
const owner = (r: Row) => str((r.Owner as Row | null | undefined)?.Name) || str(r.OwnerId);
// Attachments, files and notes linked to a record. Owner names come through the single-level
// Owner relationship; the link query only supplies document ids (polymorphic traversal is a gap).
export async function loadNotes(parentId: string, query: Query = api): Promise<NoteItem[]> {
  if (!recordId.test(parentId)) throw new ApiError(404, 'NOT_FOUND');
  const [attachments, classic, links] = await Promise.all([
    rows(`SELECT Id, Name, ContentType, BodyLength, OwnerId, Owner.Name, LastModifiedDate FROM Attachment WHERE ParentId = '${parentId}' ORDER BY LastModifiedDate DESC, Id`, query),
    rows(`SELECT Id, Title, OwnerId, Owner.Name, LastModifiedDate FROM Note WHERE ParentId = '${parentId}' ORDER BY LastModifiedDate DESC, Id`, query).catch(e => { if (limitCode(e)) throw e; return []; }), // a refusal for volume is not "no notes"
    rows(`SELECT ContentDocumentId FROM ContentDocumentLink WHERE LinkedEntityId = '${parentId}' ORDER BY Id`, query)]);
  const ids = [...new Set(links.map(l => str(l.ContentDocumentId)).filter(id => recordId.test(id)))];
  const docs: Row[] = [];
  for (let i = 0; i < ids.length; i += 100) {
    const list = ids.slice(i, i + 100).map(id => `'${id}'`).join(',');
    docs.push(...await rows(`SELECT Id, Title, FileType, FileExtension, ContentSize, LatestPublishedVersionId, OwnerId, Owner.Name, LastModifiedDate FROM ContentDocument WHERE Id IN (${list}) ORDER BY LastModifiedDate DESC, Id`, query));
  }
  const items: NoteItem[] = [
    ...attachments.map((r): NoteItem => ({ key: str(r.Id), kind: 'attachment', title: str(r.Name), type: str(r.ContentType), size: typeof r.BodyLength === 'number' ? r.BodyLength : null,
      owner: owner(r), modified: str(r.LastModifiedDate), path: `sobjects/Attachment/${encodeURIComponent(str(r.Id))}/Body` })),
    ...classic.map((r): NoteItem => ({ key: str(r.Id), kind: 'classic', title: str(r.Title), type: '', size: null,
      owner: owner(r), modified: str(r.LastModifiedDate), path: `/r/Note/${encodeURIComponent(str(r.Id))}` })),
    ...docs.map((r): NoteItem => {
      const version = str(r.LatestPublishedVersionId);
      return { key: str(r.Id), kind: str(r.FileType) === 'SNOTE' ? 'note' : 'file', title: str(r.Title), type: str(r.FileType), size: typeof r.ContentSize === 'number' ? r.ContentSize : null,
        owner: owner(r), modified: str(r.LastModifiedDate), versionId: version, extension: str(r.FileExtension), path: `sobjects/ContentVersion/${encodeURIComponent(version)}/VersionData` };
    })];
  return items.sort((a, b) => b.modified.localeCompare(a.modified));
}
export function formatSize(bytes: number | null, locale = 'en-US'): string {
  if (bytes === null) return '';
  const units = ['B', 'KB', 'MB', 'GB'];
  let value = bytes, unit = 0;
  while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit++; }
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: unit ? 1 : 0 }).format(value)} ${units[unit]}`;
}
// A file's title has no extension; add it unless the title already ends with it.
export function downloadName(item: NoteItem): string {
  const ext = item.extension?.replace(/^\./, '');
  return ext && !item.title.toLowerCase().endsWith(`.${ext.toLowerCase()}`) ? `${item.title}.${ext}` : item.title;
}
export const downloadUrl = (item: NoteItem) => `${apiBase}${item.path}`;
export class NotesState {
  items: NoteItem[] = []; loading = false; error = ''; note: NoteItem | null = null; noteText = ''; noteLoading = false; noteError = ''; downloadError = '';
  private version = 0; private noteVersion = 0; private timers = new Set<ReturnType<typeof setTimeout>>(); private parent = '';
  constructor(private query: Query = api, private blob: (path: string) => Promise<Blob> = apiBlob) {}
  cancel(): void { this.version++; this.noteVersion++; for (const t of this.timers) clearTimeout(t); this.timers.clear(); }
  async open(parentId: string): Promise<void> {
    const version = ++this.version;
    this.parent = parentId; this.loading = true; this.error = '';
    try { const items = await loadNotes(parentId, this.query); if (version === this.version) this.items = items; }
    catch (e) { if (version === this.version) { this.items = []; this.error = errorCode(e); } }
    finally { if (version === this.version) this.loading = false; }
  }
  retry(): Promise<void> { return this.open(this.parent); }
  // The note text is shown as plain text only, never as markup.
  async openNote(item: NoteItem): Promise<void> {
    const version = ++this.noteVersion;
    this.note = item; this.noteText = ''; this.noteError = ''; this.noteLoading = true;
    try { const text = await (await this.blob(item.path)).text(); if (version === this.noteVersion) this.noteText = text; }
    catch { if (version === this.noteVersion) this.noteError = 'notes.noteError'; }
    finally { if (version === this.noteVersion) this.noteLoading = false; }
  }
  closeNote(): void { this.noteVersion++; this.noteLoading = false; this.note = null; this.noteText = ''; this.noteError = ''; }
  async download(item: NoteItem): Promise<void> {
    this.downloadError = '';
    try {
      const url = URL.createObjectURL(await this.blob(item.path));
      const a = document.createElement('a'); a.href = url; a.download = downloadName(item); document.body.append(a); a.click(); a.remove();
      const timer = setTimeout(() => { this.timers.delete(timer); URL.revokeObjectURL(url); }, 10000); this.timers.add(timer);
    } catch (e) { this.downloadError = errorCode(e); }
  }
}
