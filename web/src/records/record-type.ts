import type { Description } from '../api.ts';

export interface RecordTypeInfo {
  recordTypeId: string;
  developerName: string;
  name: string;
  master: boolean;
  active: boolean;
  available: boolean;
  defaultRecordTypeMapping: boolean;
  urls: { layout: string };
}

export function availableTypes(description: Description) {
  return description.recordTypeInfos?.filter(type => type.available && !type.master) ?? [];
}

export function recordTypeName(description: Description, id: unknown) {
  if (!description.fields.some(field => field.name === 'RecordTypeId')) return undefined;
  const infos = description.recordTypeInfos ?? [];
  return infos.find(type => id == null ? type.master : type.recordTypeId === id)?.name ?? String(id ?? '');
}

export function isPersonType(info?: Pick<RecordTypeInfo, 'developerName'>): boolean {
  return info?.developerName === 'PersonAccount';
}
