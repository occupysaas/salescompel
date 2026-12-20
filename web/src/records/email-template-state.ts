import { api } from '../api.ts';
import { errorCode } from './errors.ts';
import { rows, type Query } from './query-rows.ts';

/** The active Classic text, HTML and custom templates the dialog offers (D79-16). */
export const templateQuery = "SELECT Id, Name, FolderName, Subject FROM EmailTemplate WHERE IsActive = true AND UiType = 'Aloha' AND TemplateType IN ('text','html','custom') ORDER BY FolderName, Name";
export interface EmailTemplateOption { id: string; name: string; folder: string; subject: string }
export interface TemplateGroup { folder: string; templates: EmailTemplateOption[] }

const str = (v: unknown) => typeof v === 'string' ? v : '';
/** Templates need a recipient, which only Contact and Lead pages have (D79-06). */
export const templatesOffered = (object: string) => object === 'Contact' || object === 'Lead';

export async function loadTemplates(query: Query = api): Promise<EmailTemplateOption[]> {
  const found = await rows(templateQuery, query);
  return found.map(r => ({ id: str(r.Id), name: str(r.Name), folder: str(r.FolderName), subject: str(r.Subject) })).filter(r => r.id);
}

/** Groups templates by folder, keeping the query's order. */
export function groupTemplates(list: EmailTemplateOption[]): TemplateGroup[] {
  const groups: TemplateGroup[] = [];
  for (const template of list) {
    const last = groups[groups.length - 1];
    if (last && last.folder === template.folder) last.templates.push(template);
    else groups.push({ folder: template.folder, templates: [template] });
  }
  return groups;
}

export class TemplateState {
  list: EmailTemplateOption[] = []; loading = false; error = ''; chosenId = '';
  private version = 0;
  private query: Query;
  constructor(query: Query = api) { this.query = query; }
  get chosen(): EmailTemplateOption | undefined { return this.chosenId ? this.list.find(t => t.id === this.chosenId) : undefined; }
  get groups(): TemplateGroup[] { return groupTemplates(this.list); }
  /** Forgets the last choice; loads the templates when `load` is set (once per dialog open). */
  async open(load: boolean): Promise<void> {
    const version = ++this.version;
    this.chosenId = ''; this.error = ''; this.list = [];
    if (!load) { this.loading = false; return; }
    this.loading = true;
    try { const list = await loadTemplates(this.query); if (version === this.version) this.list = list; }
    catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
  choose(id: string): void { this.chosenId = this.list.some(t => t.id === id) ? id : ''; }
  remove(): void { this.chosenId = ''; }
}
