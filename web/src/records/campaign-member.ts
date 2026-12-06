import { api } from '../api.ts';
import { recordId } from './layout.ts';
import { queryLocator } from './query-locator.ts';

export async function statusOptions(campaign: string) {
  if (!recordId.test(campaign)) return { labels: [], selected: '' };
  const q = `SELECT Label,IsDefault FROM CampaignMemberStatus WHERE CampaignId = '${campaign}' ORDER BY SortOrder`;
  const labels: string[] = [];
  let selected = '';
  let path = `query?q=${encodeURIComponent(q)}`;
  while (path) {
    const page = await api<{ records: { Label: string; IsDefault: boolean }[]; nextRecordsUrl?: string }>(path);
    for (const row of page.records) {
      labels.push(row.Label);
      if (row.IsDefault) selected = row.Label;
    }
    path = page.nextRecordsUrl ? queryLocator(page.nextRecordsUrl) : '';
  }
  return { labels, selected };
}

export function addMember(campaign: string, object: 'Lead' | 'Contact', id: string, status: string) {
  return api('sobjects/CampaignMember', 'POST', { CampaignId: campaign, [object + 'Id']: id, Status: status });
}
