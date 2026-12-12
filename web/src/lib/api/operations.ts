// Types and calls of the domain "operations" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import type { MoveJob } from './actions';
import type { FleetOperation } from './home';
import { enc, get, post } from './http';

export type OperationKind = 'rolling_restart' | 'system_patches' | 'version_upgrade';
export type OperationUnitKind = 'broker' | 'machine' | 'rack';
export type OperationState = 'programmed' | 'active' | 'ended';
export type UnitState = 'pending' | 'down' | 'catching_up' | 'checked' | 'worse' | 'marked';
export type CheckVerdict = 'same' | 'not_worse' | 'wait' | 'worse';

export interface Operation {
  id: number;
  cluster: string;
  kind: OperationKind;
  scope: { brokers?: number[]; rack?: string; machine?: string };
  unit: OperationUnitKind;
  parallel: number;
  start: number;
  end: number;
  started?: number;
  ended?: number;
  ended_by?: 'person' | 'deadline' | 'cancelled';
  author: string;
  closer?: string;
  note?: string;
  created: number;
  state: OperationState;
  /** The units by state (the list only). */
  units?: Partial<Record<UnitState, number>>;
  reported?: boolean;
}

/** A restart that no operation declared. `journal`: only the journal says it, no check was made. */
export interface SeenRestart {
  broker: number;
  down: number;
  back?: number;
  synced?: number;
  state: 'down' | 'catching_up' | 'checked' | 'worse' | 'no_before' | 'unsettled' | 'journal';
  deduced?: boolean;
  checks?: UnitChecks;
  how?: string;
  how_by?: string;
}

/** Restarts that follow one another (a machine, a rolling restart nobody declared); `from` is the key of `around?seen=`. */
export interface SeenGroup {
  from: number;
  to?: number;
  restarts: SeenRestart[];
}

export interface OperationList {
  operations: Operation[] | null;
  jobs: MoveJob[] | null;
  /** Stretches of changes of replicas that no job of Koncierge explains. */
  outside: { from: number; to: number; count: number }[] | null;
  /** The history could not be read: no bar outside Koncierge says nothing. */
  outside_missing?: boolean;
  /** Only the last 50 jobs are listed and the oldest listed starts after the period began. */
  jobs_more?: boolean;
  seen?: SeenGroup[] | null;
  seen_more?: number;
  seen_journal_missing?: boolean;
}

/** One thing that happened near an operation (never said to be caused by it). */
export interface AroundLine {
  key: string;
  count: number;
  brokers?: number[];
  groups?: number;
  names?: string[];
  outside?: number;
  unknown?: number;
  bars?: number;
  /** Names drawn from the journal of audit: operators of the cluster only. */
  by?: string[];
  /** What the events themselves say of who acted (the name of an ACL's actor): open to a reader. */
  actors?: string[];
  audit_ids?: number[];
}

export interface AroundGap {
  type: string;
  from: number;
  to: number;
}

export interface Around {
  state: 'pending' | 'done' | 'not_computed';
  /** Pending: when it is worked out. */
  due_at?: number;
  grouped?: AroundLine[];
  head?: AroundLine[];
  rest?: AroundLine[];
  jobs?: number[];
  rest_more?: number;
  gaps?: AroundGap[];
  missing?: boolean;
}

export interface CheckPoint {
  name: 'isr' | 'leaders' | 'config' | 'peers' | 'agents' | 'cluster';
  verdict: CheckVerdict;
  detail?: string;
  before?: number;
  now?: number;
}

export interface UnitChecks {
  at: number;
  verdict: CheckVerdict;
  points: CheckPoint[];
}

export interface OperationUnit {
  operation: number;
  unit: string;
  state: UnitState;
  down?: number;
  back?: number;
  synced?: number;
  restarts?: number;
  deduced?: boolean;
  overlap?: boolean;
  early?: boolean;
  checks?: UnitChecks;
  marked_by?: string;
}

export interface UnitDef {
  id: string;
  kind: OperationUnitKind;
  brokers: number[];
  rack: string;
  machine?: string;
}

export interface AdviceCandidate {
  unit: string;
  safe: boolean;
  offline: number;
  under_min_isr: number;
  structural: number;
}

export interface OperationAdvice {
  kind: 'over' | 'wait_isr' | 'wait_leaders' | 'go' | 'blocked' | 'done' | 'stale';
  touch?: string[];
  beyond?: string[];
  go?: string[];
  eta?: number;
  out_of_isr?: number;
  candidates?: AdviceCandidate[];
}

export interface ClusterState {
  brokers: number;
  offline: number;
  under_min_isr: number;
  under_replicated: number;
}

export interface OperationSnapshot {
  at: number;
  leaders: Record<string, number>;
  preferred: Record<string, number>;
  replicas: Record<string, number>;
  out_of_isr: Record<string, number>;
  config?: Record<string, Record<string, string>>;
  agents?: Record<string, boolean>;
  cluster: ClusterState;
}

export interface ExpectedAlert {
  id: string;
  kind: string;
  unit?: string[];
  from: number;
  to: number;
}

export interface SeqEvent {
  at: number;
  unit: string;
  kind: 'down' | 'back' | 'synced' | 'checked' | 'deduced' | 'marked';
  verdict?: CheckVerdict;
}

export interface Risk {
  kind: 'under_min_isr' | 'partitions_offline' | 'loss_sent' | 'overlap' | 'early';
  unit?: string;
  alert?: string;
  from: number;
  to?: number;
}

export interface EpisodeRef {
  id: number;
  alert: string;
  kind: string;
  subject?: string;
  from: number;
  to?: number;
}

export interface OperationReport {
  start: number;
  end: number;
  duration: number;
  ended_by: string;
  sequence: SeqEvent[];
  restarts: number;
  forgotten: string[];
  unseen: string[];
  risks: Risk[];
  expected: EpisodeRef[];
  silenced: EpisodeRef[];
  sent: EpisodeRef[];
  /** Alerts linked to a root, held back with it: nothing was sent for them yet. */
  linked: EpisodeRef[];
  before: ClusterState;
  after: ClusterState;
  leaders_before: Record<string, number>;
  leaders_after: Record<string, number>;
  not_preferred: number;
  units: OperationUnit[];
}

export interface OperationDetail {
  operation: Operation;
  state: OperationState;
  units: OperationUnit[] | null;
  defs: UnitDef[] | null;
  advice?: OperationAdvice;
  within?: string[];
  beyond?: string[];
  expected?: ExpectedAlert[];
  before?: OperationSnapshot;
  report?: OperationReport;
  around?: Around;
}

export interface OperationBody {
  kind: OperationKind;
  brokers: number[];
  rack?: string;
  machine?: string;
  unit: OperationUnitKind;
  parallel: 1 | 2;
  start?: number;
  hours: number;
  note?: string;
}

export interface PreviewUnit {
  unit: string;
  brokers: number[];
  rack: string;
  machine?: string;
  /** The alert of its loss will be expected (nothing sent). */
  expected: boolean;
  offline: number;
  under_min_isr: number;
  structural: number;
  safe: boolean;
}

export interface OperationPreview {
  units: PreviewUnit[] | null;
  structural: { name: string; partitions: number }[] | null;
  safe: boolean;
  before: ClusterState;
  usual_ms: number;
  overlap?: Operation;
  from: number;
  to: number;
}

export const operationsApi = {
  /** `outside: false` leaves out the bars outside Koncierge (the bands do not read them). */
  operations: (c: string, from: number, to: number, s?: AbortSignal, outside = true) =>
    get<OperationList>(`/clusters/${enc(c)}/operations`, outside ? { from, to } : { from, to, outside: 0 }, s),
  operationAround: (c: string, key: { job: number } | { seen: number }, s?: AbortSignal) => get<Around>(`/clusters/${enc(c)}/operations/around`, key, s),
  /** The operation declared and in progress (the line at the top of the pages), `null` when none. */
  operationCurrent: (c: string, s?: AbortSignal) => get<{ current: FleetOperation | null }>(`/clusters/${enc(c)}/operations/current`, {}, s),
  operation: (c: string, id: number, s?: AbortSignal) => get<OperationDetail>(`/clusters/${enc(c)}/operations/${id}`, {}, s),
  operationPreview: (c: string, body: OperationBody) => post<OperationPreview>(`/clusters/${enc(c)}/operations/preview`, body),
  operationDeclare: (c: string, body: OperationBody) => post<{ id: number; start: number; end: number }>(`/clusters/${enc(c)}/operations`, body),
  operationEnd: (c: string, id: number) => post<void>(`/clusters/${enc(c)}/operations/${id}/end`),
  operationCancel: (c: string, id: number) => post<void>(`/clusters/${enc(c)}/operations/${id}/cancel`),
  operationMark: (c: string, id: number, unit: string) => post<void>(`/clusters/${enc(c)}/operations/${id}/units/${enc(unit)}/mark`),
};

/** One stretch during which a broker ran one version (`to` 0 while it holds). */
export interface VersionSpan {
  from: number;
  to: number;
  /** "3.9", empty when not known. */
  line: string;
  /** "3.9.1" when the agent gave it. */
  patch?: string;
  source: 'features' | 'api_versions' | 'agent' | string;
}
/** A stretch away of a broker (`to` 0 while it is not back). */
export interface VersionStop {
  from: number;
  to: number;
  /** The departure is not read: `from` is the start of the period, not the date of the stop. */
  early?: boolean;
}
export interface BrokerVersions {
  broker: number;
  host: string;
  rack?: string;
  spans: VersionSpan[] | null;
  stops: VersionStop[] | null;
  /** Gone from the last map read: its version is the last one known, not one it runs. */
  lost?: boolean;
}
export interface VersionHost {
  host: string;
  rack?: string;
  brokers: number[];
  mixed: boolean;
}
export interface Versions {
  partial?: boolean;
  /** A version_upgrade operation is declared and in progress: the mix is expected. */
  upgrade?: boolean;
  /** The date of the capture that the answer rests on, and whether it is older than the limit of freshness (what is shown may have changed). */
  read_at?: number;
  stale?: boolean;
  /** The start of the mix of versions, by the rule of the alert (worked out by the server); `mixed_at_least`: no moment without it is known. */
  mixed_since?: number;
  mixed_at_least?: boolean;
  from: number;
  to: number;
  brokers: BrokerVersions[] | null;
  groups: VersionHost[] | null;
}

export type ReadyVerdict = 'yes' | 'yes_but' | 'wait' | 'no' | 'unknown';
export interface RestartReady {
  unit: string;
  kind: OperationUnitKind;
  brokers: number[];
  at: number;
  ready: {
    verdict: ReadyVerdict;
    reasons: string[] | null;
    quorum: 'kept' | 'lost' | 'not_applicable';
    counts: Partial<Record<'partitions' | 'hopeless' | 'offline' | 'under_min' | 'acks_all_refused' | 'acks_all_topics' | 'already' | 'out_of_isr' | 'reassigning' | 'unread' | 'leaders' | 'group_coordinators' | 'txn_coordinators', number>>;
  };
}

export type DemotionState = 'running' | 'paused' | 'cancelling' | 'finishing' | 'done' | 'cancelled';
export interface Demotion {
  job: number;
  state: DemotionState;
  reason?: string;
  away: number[];
  open: number;
  /** Among `open`, those whose old first replica is in sync (given back by « what is ready »), and the others. */
  ready?: number;
  not_ready?: number;
  /** Absent when the state of the leaders cannot be judged. */
  held?: number;
  failed: number;
  created: number;
}
export interface LeadershipAway {
  demotions: Demotion[] | null;
  /** The leaders the demotions still hold, those of all the brokers set aside, and the others; all three absent when the state is unknown. */
  held?: number;
  away_leaders?: number;
  left?: number;
  /** The leaders each broker set aside leads at the last capture, by broker id (0 included); absent when unknown. */
  leaders?: Record<string, number>;
  /** True when the journal was read only in part: more demotions exist than the list shows, so the count does not cover everything. */
  partial?: boolean;
  /** Why the state cannot be judged (`no_reading`, `capture_old`, `journal_unreadable`); absent when it can. */
  unknown?: string;
  at: number;
}

export const versionsApi = {
  versions: (c: string, from: number, to: number, s?: AbortSignal) => get<Versions>(`/clusters/${enc(c)}/versions`, to > 0 ? { from, to } : { from }, s),
  restartReady: (c: string, unit: { broker: string } | { machine: string } | { rack: string }, s?: AbortSignal) => get<RestartReady>(`/clusters/${enc(c)}/restart-ready`, unit, s),
  leadershipAway: (c: string, s?: AbortSignal) => get<LeadershipAway>(`/clusters/${enc(c)}/leadership-away`, {}, s),
};
