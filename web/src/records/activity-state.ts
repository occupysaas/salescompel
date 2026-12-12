import { api, ApiError, type RecordData } from '../api.ts';
import { recordId } from './layout.ts';
import { rows, type Query } from './query-rows.ts';
import { limitCode } from './errors.ts';

export const activityParents = ['Account', 'Contact', 'Lead', 'Opportunity', 'Campaign'];
export type ActivityAction = 'task' | 'call' | 'event';
export interface ActivityRow {
  id: string; kind: 'task' | 'event'; subject: string; who: string; what: string;
  date: string; status: string; owner: string; path: string;
}
const isWho = (object: string) => object === 'Contact' || object === 'Lead';
export function newActivityDefaults(kind: ActivityAction, object: string, id: string, today: string): Record<string, string> {
  return {
    [isWho(object) ? 'WhoId' : 'WhatId']: id,
    ...(kind === 'call' ? { Status: 'Completed', TaskSubtype: 'Call', ActivityDate: today } : {}),
  };
}
const name = (row: unknown) => String((row as RecordData | null)?.Name ?? '');
function eventIsOpen(event: RecordData, now: number): boolean {
  const end = String(event.EndDateTime);
  if (!event.IsAllDayEvent) return Date.parse(end) >= now;
  // Midnight UTC encodes the inclusive last calendar date of an all-day event.
  const nextDay = new Date(end.slice(0, 10) + 'T00:00:00');
  nextDay.setDate(nextDay.getDate() + 1);
  return now < nextDay.getTime();
}
export async function loadActivities(object: string, id: string, query: Query = api): Promise<{ open: ActivityRow[]; history: ActivityRow[] }> {
  if (!recordId.test(id)) throw new ApiError(404, 'NOT_FOUND');
  const filter = isWho(object) ? `WhoId = '${id}'` : `WhatId = '${id}'` + (object === 'Account' ? ` OR AccountId = '${id}'` : '');
  const select = 'SELECT Id, Subject, Who.Name, What.Name, What.Type, Owner.Name, ActivityDate';
  const [tasks, events] = await Promise.allSettled([
    rows(`${select}, IsClosed, Status FROM Task WHERE ${filter} ORDER BY Id`, query),
    rows(`${select}, IsAllDayEvent, StartDateTime, EndDateTime, DurationInMinutes FROM Event WHERE ${filter} ORDER BY Id`, query),
  ]);
  // A refusal for volume is shown: a list without the other half would look complete.
  for (const result of [tasks, events]) if (result.status === 'rejected' && limitCode(result.reason)) throw result.reason;
  if (tasks.status === 'rejected' && events.status === 'rejected') {
    for (const { reason } of [tasks, events]) {
      if (!(reason instanceof ApiError && ['INVALID_TYPE', 'INSUFFICIENT_ACCESS_OR_READONLY'].includes(reason.code))) throw reason;
    }
  }
  const open: ActivityRow[] = [], history: ActivityRow[] = [];
  const now = Date.now();
  for (const [kind, result] of [['task', tasks], ['event', events]] as const) {
    if (result.status === 'rejected') continue;
    for (const r of result.value) {
      const task = kind === 'task';
      const active = task ? r.IsClosed === false : eventIsOpen(r, now);
      (active ? open : history).push({
        id: String(r.Id), kind, subject: String(r.Subject ?? ''), who: name(r.Who), what: name(r.What), owner: name(r.Owner),
        date: String((task || r.IsAllDayEvent ? r.ActivityDate : r.StartDateTime) ?? ''),
        status: String((task ? r.Status : r.DurationInMinutes) ?? ''),
        path: `/r/${task ? 'Task' : 'Event'}/${encodeURIComponent(String(r.Id))}`,
      });
    }
  }
  const sort = (direction: number) => (a: ActivityRow, b: ActivityRow) =>
    a.date && b.date ? direction * (Date.parse(a.date) - Date.parse(b.date)) : Number(!a.date) - Number(!b.date);
  return { open: open.sort(sort(1)), history: history.sort(sort(-1)) };
}
