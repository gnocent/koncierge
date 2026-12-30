// Types and call of the domain "chronicle" of the koncierge REST API (internal/chronicle, internal/clusters/chronicle_*.go): what changed
// around an object, near it in time. It says what lies close in time, never what caused what.
import { enc, get, post, put, send } from './http';

export type ChronicleKind = 'cluster' | 'broker' | 'topic' | 'group' | 'connector';
/** Where an element comes from. */
export type ChronicleSource = 'event' | 'gesture' | 'episode' | 'operation' | 'job' | 'annotation' | 'gap';
/** How an element relates to the object asked for (`self`, or one hop away; `cluster` for what belongs to no object). */
export type ChronicleRelation = string;

export interface ChronicleObject {
  kind: ChronicleKind | 'team' | string;
  name: string;
}

export interface ChronicleItem {
  source: ChronicleSource;
  /** The event type, the action of a gesture, the alert of an episode, the nature (`note`, `change`) of an annotation. */
  type?: string;
  /** 0 or absent: an instant, at `ts`. Otherwise `ts_lo` to `ts` is an interval (a date seen late). */
  ts_lo?: number;
  ts: number;
  object: ChronicleObject;
  relation?: ChronicleRelation;
  count?: number;
  /** An episode, an operation or a job not ended: `ts` is then the end of the window. */
  ongoing?: boolean;
  ref?: number;
  gesture_id?: number;
  actor?: string;
  /** An event: the file of its week (with `ref`, names it), its old and new values, and the author it carries itself. */
  week?: string;
  details?: Record<string, unknown>;
  author?: string;
  /** An annotation: what was written. */
  text?: string;
  /** The identity of the element in its answer (the server makes it unique: source, week, reference). */
  key?: string;
  /** An ACL: what it covers of the object. */
  covers?: string;
}

/** "Just before": the three steps by distance around an object, in the window [at - back, at). */
export interface ChronicleBefore {
  at: number;
  back: number;
  self: ChronicleItem[];
  near: ChronicleItem[];
  late?: ChronicleItem[];
  /** The holes of the collection that meet the window. */
  gaps?: ChronicleItem[];
  elsewhere?: Record<string, number>;
  older?: ChronicleItem;
}

export interface ChronicleAnswer {
  object: ChronicleObject;
  items: ChronicleItem[];
  /** The bounds cut the answer: said on screen. */
  partial?: boolean;
  /** The first reading of the collection has not come. */
  pending?: boolean;
  /** False: the reader does not read the journal, so no gesture is in the answer. */
  gestures: boolean;
  /** How many neighbours were left out. */
  near_more?: number;
  before?: ChronicleBefore;
  /** The date (ms) of the state the neighbours come from, and whether it is today's, not that of the window. */
  near_at?: number;
  near_today?: boolean;
  /** How fresh the reading of the cluster is: `late` and `none` say a collection that has stopped or never read. */
  collection?: { state: 'ok' | 'late' | 'none'; last_seen?: number };
}

export interface ChronicleQuery {
  kind: ChronicleKind;
  name?: string;
  from?: number;
  to?: number;
  near?: 'self' | 'near';
  before?: number;
  back?: '30m' | '2h' | '24h';
}

export const chronicleApi = {
  chronicle: (c: string, q: ChronicleQuery, s?: AbortSignal) =>
    get<ChronicleAnswer>(`/clusters/${enc(c)}/chronicle`, { ...q }, s),
};

/** What a person writes (internal/clusters/annotations.go); `updated` is the stamp read, for a change. */
export interface AnnotationBody {
  nature: string;
  scope: string;
  name: string;
  from: number;
  to: number;
  text: string;
  ref: string;
  updated?: number;
}

export interface Annotation extends AnnotationBody {
  id: number;
  cluster: string;
  author: string;
  created: number;
  updated: number;
}

export const addAnnotation = (cluster: string, body: AnnotationBody) => post<Annotation>(`/clusters/${enc(cluster)}/annotations`, body);
export const changeAnnotation = (cluster: string, id: number, body: AnnotationBody) => put<Annotation>(`/clusters/${enc(cluster)}/annotations/${id}`, body);
export const removeAnnotation = (cluster: string, id: number) => send<void>('DELETE', `/clusters/${enc(cluster)}/annotations/${id}`);

/** One annotation, by its number: a refusal 404 says it is gone, anything else says only that it could not be read. */
export const getAnnotation = (cluster: string, id: number) => get<Annotation>(`/clusters/${enc(cluster)}/annotations/${id}`);

/** The annotations that touch [from, to] (ms), the oldest first. */
export const listAnnotations = (cluster: string, from: number, to: number) => get<{ items: Annotation[] }>(`/clusters/${enc(cluster)}/annotations`, { from, to });

/** What the head of the Events screen reads of `/chronicle/lanes`; see the contract for every field. Dates in ms. */
export interface LanesAnswer {
  from: number;
  to: number;
  partitions_from?: number;
  /** A reading was cut: the counts are at least what is said. */
  partial?: boolean;
  /** Absent for who is not an operator of the cluster: the journal is not read. */
  gestures?: { total: number };
  /** `since`: true start of a hole still open that began before the period. */
  gaps: { from: number; to: number; ongoing: boolean; since?: number }[];
  moment?: {
    /** Absent: not looked for. */
    explained?: 'operation' | 'gesture' | 'none';
    at?: number;
    end?: number;
    kind?: 'brokers' | 'disk' | 'partitions' | 'alert';
    level?: 'severe' | 'warn' | 'info';
    episodes?: number[];
    brokers?: number[];
    machine?: string;
    rack?: string;
    dir?: string;
    how?: string;
    how_by?: string;
    taken_by?: string;
    taken?: number;
    channels?: string[];
    alerts: number;
    still_open: number;
    groups?: string[];
    /** Told when `groups` is cut: the one to count. */
    groups_total?: number;
    /** The counts of partitions stop where the reading did. */
    at_least?: boolean;
    leaders?: number;
    /** [at, partitions that miss a copy] */
    isr?: [number, number][];
    partitions?: number;
    offline?: number;
    offline_ms?: number;
  };
  alerts: { id: number; alert: string }[];
  events: {
    total: number;
    /** Distinct objects the events are about, over the whole period. */
    objects?: number;
    severities: Partial<Record<'severe' | 'warn' | 'info' | 'expected', number>>;
    /** Holes of the collection by level, apart from `total` and `severities`; a level without one is absent. */
    holes: Partial<Record<'severe' | 'warn' | 'info' | 'expected', number>>;
    told: { ts: number; type: string; level: 'severe' | 'warn'; subject: string; count: number }[];
  };
}

/** The whole answer of `/chronicle/lanes`, as the drawing reads it: the head above, and what the lanes are made of. */
export interface LanesRead extends LanesAnswer {
  step_ms: number;
  focus?: { from: number; to: number; step_ms: number };
  gestures?: {
    total: number;
    /** [at, total, failed, denied] */
    cells: [number, number, number, number, number?][]; // [at, n, failed, denied, unsure]
    inner?: [number, number, number, number, number?][];
    items: { id: number; change_id?: string; ts: number; actor: string; action: string; target?: string; leaders?: Leaders; off?: boolean; nature: 'gesture' | 'read' | 'denied' | 'failed' | 'change'; failed?: boolean; unsure?: boolean }[];
  };
  moment?: NonNullable<LanesAnswer['moment']> & { from: number; to: number };
  partial?: boolean;
  alerts: {
    id: number;
    alert: string;
    kind: string;
    severity: 'info' | 'warn' | 'severe';
    object: ChronicleObject;
    objects?: string[];
    from: number;
    to?: number;
    taken?: number;
    follows?: { episode: number; how: 'established' | 'time' };
  }[];
  operations: { id: string; source: 'declared' | 'job' | 'seen'; kind?: string; state: string; from: number; to?: number; by?: string; brokers: number[] }[];
  notes?: Annotation[];
  events: LanesAnswer['events'] & {
    /** Cells: [at, n, expected, warn, severe]; `inner`: those of the focus. */
    kinds: { kind: string; total: number | null; cells: [number, number, number, number, number][]; inner?: [number, number, number, number, number][] }[];
  };
}

export const readLanes = (cluster: string, q: Record<string, string | number | undefined>, s?: AbortSignal) => get<LanesRead>(`/clusters/${enc(cluster)}/chronicle/lanes`, q, s);

/** What the head of the Journal reads of `/chronicle/gestures`. */
/** Which election of leaders an entry was; absent: the preferred ones, or another action. */
export type Leaders = 'balance' | 'away';

export interface GesturesAnswer {
  total: number;
  natures: Partial<Record<'gesture' | 'read' | 'denied' | 'failed' | 'unsure' | 'change', number>>;
  people: number;
  rows: { key: string; kind?: 'person' | 'program' | 'outside' | 'nobody'; total: number; denied?: number; failed?: number; unsure?: number; items: { id: number; change_id?: string; ts: number; actor: string; target?: string; unsure?: boolean; nature: 'gesture' | 'read' | 'denied' | 'failed' | 'change' }[] }[];
  rest?: { total: number; denied?: number };
  /** A bound cut the reading: the counts are floors. */
  partial?: boolean;
  /** Clusters whose changes could not be read. */
  missing?: string[];
}

/** `/chronicle/gestures/{entry}`: what one gesture was followed by. `effects` absent: not seen (`effects_why`: never will be); empty: read, nothing. */
export interface GestureOpened {
  entry: { id: number; ts: number };
  result: 'done' | 'partial' | 'failed' | 'denied' | 'unknown';
  effects?: { ts: number; type: string; severity: string; subject: string }[];
  effects_total?: number;
  effects_why?: 'not_followed' | 'cut';
  partial?: boolean;
  closed?: { id: number; alert: string; kind: string; from: number; to: number }[];
}
