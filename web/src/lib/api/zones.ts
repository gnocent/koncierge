// Types and calls of the domain "zones" of the koncierge REST API: the labels that the super administrator puts on the zones of the screens.
import { enc, get, send } from './http';
import type { Domain, ZoneDecision, ZoneState } from '../zones/types';

/** The label of one zone: what the user decides for it. Every field but `at` and `by` is optional. */
export interface ZoneLabel {
  domain?: Domain;
  screen?: string;
  view?: string;
  state?: ZoneState;
  decision?: ZoneDecision;
  comment?: string;
  /** When and by whom it was saved: set by the server. */
  at: string;
  by: string;
}

/** What the user writes: the label without the date and the author. An empty one clears the label. */
export type ZoneLabelBody = Omit<ZoneLabel, 'at' | 'by'>;

export const zonesApi = {
  /** GET /api/v1/zones/labels: the labels by zone id. */
  zoneLabels: async () => (await get<{ labels: Record<string, ZoneLabel> }>('/zones/labels')).labels ?? {},
  /** PUT /api/v1/zones/labels/{id}: saves the label; an empty body clears it (null comes back). */
  putZoneLabel: async (id: string, body: ZoneLabelBody) => (await send<{ label: ZoneLabel | null }>('PUT', `/zones/labels/${enc(id)}`, body)).label,
};
