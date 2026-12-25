import { api } from '../api.ts';
import { listEmailApi } from '../records/list-email-state.ts';
import type { Sources } from './home-state.ts';
import type { Row } from './home-api.ts';

/** The records the person opened last, of every object; the card picks its own. */
export const recent: Sources = { recent: { objects: ['Contact', 'Account'], load: () => api<Row[]>('recent?limit=200') } };
export const emails: Sources = { emails: { load: () => listEmailApi().list() } };
