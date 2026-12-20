// Types and calls of the domain "dashboard" (the custom board of the person signed in) of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, post, put, send } from './http';
import type { CurvePoint, Flow } from './flow';
import type { FleetItem, FleetLine, FleetTopology } from './home';

/** Which objects a block is about; `of` (readers only) names the topics whose readers are wanted. */
export interface DashboardSelection {
  mode: 'names' | 'pattern' | 'top' | 'readers';
  /** 12 at most. */
  names?: string[];
  /** A prefix and a trailing `*` only. */
  pattern?: string;
  n?: number;
  /** The measure that ranks, for `top`. */
  by?: string;
  of?: DashboardSelection;
}

/** One block of a dashboard: the information (object, selection, measure, reduce, window) and its form. */
export interface DashboardBlock {
  id: string;
  form: string;
  /** Plain text, 60 characters at most. */
  title: string;
  /** Size in cells. */
  w: number;
  h: number;
  /** One cluster, except for the cluster_state form. */
  clusters: string[];
  object: 'cluster' | 'broker' | 'rack' | 'topic' | 'group';
  selection: DashboardSelection;
  measure: string;
  reduce: 'each' | 'sum' | 'max';
  window: 'now' | '1h' | '24h' | '7d' | '15d';
}

/** A block of the global dashboard that uses a cluster the caller no longer sees: its place, nothing of what it showed. */
export interface InaccessibleBlock {
  id: string;
  form: string;
  w: number;
  h: number;
  inaccessible: true;
}

export interface DashboardSize {
  w: number;
  h: number;
}

/** The sizes a form admits. */
export interface DashboardForm {
  name: string;
  min: DashboardSize;
  default: DashboardSize;
  max: DashboardSize;
}

/** The place of a block on the grid of 12 columns. */
export interface DashboardPos {
  col: number;
  row: number;
}

/** The data of a block as the page draws it. `value` and `trend` are absent when the object has no reading; `points` is [] for a series with no point and absent where the form draws none. */
export interface DashboardObject {
  name: string;
  value?: number;
  trend?: number;
  points?: CurvePoint[];
  /** The object has left the topology: no value, `last_at` is the date of its last point. */
  gone?: boolean;
  last_at?: number;
}

/** The value of a cluster measure (cluster_issues, cluster_partitions, cluster_alerts). */
export interface DashboardClusterValue {
  value: number;
  parts?: Record<string, number>;
  /** The state of the cluster: out of ok, no figure is made up. */
  state: string;
  /** Unix ms of the last reading, 0 when none. */
  at: number;
}

/** The heat map of a block of the form heat: one row per object, `hours` columns of `step` seconds from `from` (unix s); a cell is null where nothing was measured. */
export interface DashboardHeat {
  from: number;
  step: number;
  hours: number;
  median: number;
  rows: { name: string; cells: (number | null)[]; gone?: boolean }[];
}

/** One cluster of a block of the form cluster_state: what the fleet shows of it, or the place of a cluster the caller no longer sees. */
export type DashboardClusterRow = { item: FleetItem; lines: FleetLine[]; topology?: FleetTopology } | { inaccessible: true };

/** GET …/dashboard/blocks/{id}/data. */
export interface DashboardBlockData {
  form: string;
  unit: string;
  /** Unix ms of the last reading of the cluster, 0 when none. */
  at: number;
  state: string;
  /** The objects set aside beyond what the form draws. */
  more: number;
  objects: DashboardObject[];
  cluster?: DashboardClusterValue;
  /** The flow of the topics of a block of the form flow (the objects stay empty); absent when the block names no topic. */
  flow?: Flow;
  /** The heat map of a block of the form heat. */
  heat?: DashboardHeat;
  /** The clusters of a block of the form cluster_state. */
  clusters?: DashboardClusterRow[];
}

/** A block ready to add on the empty board of a cluster, with its data. */
export interface DashboardProposal {
  block: DashboardBlock;
  data: DashboardBlockData;
}

/** The dashboard as read or returned by a write; a block is a DashboardBlock, or an InaccessibleBlock on the global one. */
export interface DashboardView {
  version: number;
  blocks: (DashboardBlock | InaccessibleBlock)[];
  /** The place of each block, in the order of `blocks`. */
  layout: DashboardPos[];
  rows: number;
  forms: DashboardForm[];
  /** Set by the read of the board of a cluster without any block. */
  proposal?: DashboardProposal[];
}

/** Code of the 409 of `undo` when no batch is left (an ApiError whose `code` is this). */
export const NOTHING_TO_UNDO = 'nothing_to_undo';

/** The base of the routes: the board of a cluster, or the global one when `cluster` is absent. */
const base = (cluster?: string) => (cluster ? `/clusters/${enc(cluster)}/dashboard` : '/dashboard');

export const dashboardApi = {
  dashboard: (cluster?: string, s?: AbortSignal) => get<DashboardView>(base(cluster), {}, s),
  /** Adds the block or replaces the one with this id. */
  dashboardPutBlock: (b: DashboardBlock, cluster?: string) => put<DashboardView>(`${base(cluster)}/blocks/${enc(b.id)}`, b),
  dashboardRemoveBlock: (id: string, cluster?: string) => send<DashboardView>('DELETE', `${base(cluster)}/blocks/${enc(id)}`),
  /** Moves the block to the index `to` of the list. */
  dashboardMoveBlock: (id: string, to: number, cluster?: string) => post<DashboardView>(`${base(cluster)}/blocks/${enc(id)}/move`, { to }),
  dashboardResizeBlock: (id: string, w: number, h: number, cluster?: string) => post<DashboardView>(`${base(cluster)}/blocks/${enc(id)}/resize`, { w, h }),
  /** Undoes the last batch; a 409 with the code NOTHING_TO_UNDO when none is left. */
  dashboardUndo: (cluster?: string) => post<DashboardView>(`${base(cluster)}/undo`),
  dashboardBlockData: (id: string, cluster?: string, s?: AbortSignal) => get<DashboardBlockData>(`${base(cluster)}/blocks/${enc(id)}/data`, {}, s),
  /** The scopes where the caller has a dashboard: a cluster id, "" for the global one. */
  dashboardScopes: (s?: AbortSignal) => get<{ scopes: string[] }>('/dashboard/scopes', {}, s).then((r) => r.scopes),
};
