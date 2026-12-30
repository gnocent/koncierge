// Types and calls of the domain "operations" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import type { MoveJob, MovePause } from './actions';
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
  /** From the report once ended, from the engine while in progress (the list only); absent: neither says it. */
  held?: number;
  not_preferred?: number;
  restarts?: number;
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
  outside: { from: number; to: number; count: number; partitions?: number }[] | null;
  /** Distinct partitions moved outside Koncierge over the period, each once: the bars add up to more when one moved in several. */
  outside_partitions?: number;
  /** The history could not be read: no bar outside Koncierge says nothing. */
  outside_missing?: boolean;
  /** The bound of 200 jobs was reached within the period. */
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
  marked_at?: number;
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
  unknown?: boolean;
  quorum_unplaced?: boolean;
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
  /** Alerts dated as sent that no channel received; absent from an older report. */
  unsent?: EpisodeRef[];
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
  /** The three below come from the route of one operation; each is absent when it is not known. */
  course?: OperationCourse;
  held?: ExpectedAlert[];
  forecast?: OperationForecast;
}

/** Over the whole cluster, one point per step: [at, under replicated, under min ISR, offline], the worst of each. */
export interface OperationCourse {
  step_ms: number;
  points: [number, number, number, number][];
  /** [at, leaders away], in steps. */
  leaders?: [number, number][];
  before?: number;
  most?: number;
  /** [from, to] with nothing measured. */
  gaps?: [number, number][];
}

/** An estimate of what is to come, in ms; a time absent already happened or cannot be told. */
export interface UnitForecast {
  unit: string;
  down?: number;
  back?: number;
  synced?: number;
  checked?: number;
}

export interface OperationForecast {
  units?: UnitForecast[];
  /** Absent: the end is not known. */
  end_ms?: number;
  earliest?: boolean;
  late?: { unit: string; since: number; usual_ms: number; alert_at?: number; released_at?: number; alert_episode?: number; notified_at?: number };
  from?: 'observed' | 'usual';
}

/** Partitions with a replica on the unit (`of`), those not in the ISR (`left`), and its leaders. */
export interface UnitImpact {
  missing: { left: number; of: number };
  leaders: number;
}

export interface LiveSeen extends SeenGroup {
  alerts: { sent: number; open: number; episode?: number };
  /** Absent or 0: not known. */
  usual_ms?: number;
}

export interface LiveWork {
  /** The action of the job; reassignment for what was started elsewhere. */
  kind: string;
  job?: number;
  external?: boolean;
  brokers?: number[];
  from?: number;
  done?: number;
  of?: number;
  failed?: number;
  percent?: number;
  eta_state?: string;
  end_ms?: number;
  ready?: number;
  not_ready?: number;
  /** `since` is the last change of the job: the pause may be older. */
  blocked?: { since?: number; reason?: string; detail?: MovePause };
}

/** Everything the screen of the work in progress reads (`/operations/live`). */
export interface OperationsLive {
  at?: number;
  every_ms: number;
  stale?: boolean;
  /** The one in progress, else the next programmed one. */
  operation?: OperationDetail;
  forecast?: OperationForecast;
  impact?: Record<string, UnitImpact>;
  ahead?: [number, number][];
  now?: { under_replicated: number; under_min_isr: number; offline: number; leaders_away?: number; copies?: { left: number; of: number } };
  course?: OperationCourse;
  held?: ExpectedAlert[];
  seen_open?: LiveSeen[];
  work?: LiveWork[];
  next?: Operation[];
  ended: number;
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
  quorum_unplaced?: boolean;
}

export interface OperationPreview {
  units: PreviewUnit[] | null;
  structural: { name: string; partitions: number }[] | null;
  safe: boolean;
  before: ClusterState;
  /** 0: not known. */
  usual_ms: number;
  forecast?: OperationForecast;
  overlap?: Operation;
  from: number;
  to: number;
}

export const operationsApi = {
  /** `outside: false` leaves out the bars outside Koncierge (the bands do not read them). */
  operations: (c: string, from: number, to: number, s?: AbortSignal, outside = true) =>
    get<OperationList>(`/clusters/${enc(c)}/operations`, outside ? { from, to } : { from, to, outside: 0 }, s),
  operationsLive: (c: string, s?: AbortSignal) => get<OperationsLive>(`/clusters/${enc(c)}/operations/live`, {}, s),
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
/** A broker and the version it runs, as the climb counts it. */
export interface ClimbBroker {
  broker: number;
  version: string;
}
/** Where the move of the brokers from a version to another stands (`GET …/versions`). `order`, `every_ms`, `end` and `next` are absent at a past date. */
export interface Climb {
  state: 'going' | 'to_finalize';
  from?: string;
  to: string;
  since?: number;
  declared?: { id: number; by: string; at: number; unit: string; version?: string };
  unit: 'broker' | 'machine' | 'rack';
  done?: ClimbBroker[];
  left?: ClimbBroker[];
  off?: ClimbBroker[];
  unread?: number[];
  down?: number[];
  patch_unread?: number;
  order?: string[];
  every_ms?: number;
  end?: number;
  /** `end` is the soonest possible, no usual duration being known. */
  earliest?: boolean;
  next?: { unit: string; brokers: number[]; ready: RestartReady['ready']; others?: { broker: number; copies: number; late: number }[] };
}
export interface KafkaFeatureRef {
  id: string;
  url: string;
}
export interface NextLine {
  line: string;
  brings?: KafkaFeatureRef[];
  latest?: boolean;
  url: string;
}
export interface Versions {
  climb?: Climb;
  /** The finalised line of the metadata; absent when not read, and at a past date. */
  finalized?: { line: string; level_name: string; can?: string };
  opens?: KafkaFeatureRef[];
  back?: boolean;
  nexts?: NextLine[];
  nexts_why?: 'zookeeper' | 'too_old' | 'unread';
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
    quorum: 'kept' | 'lost' | 'unknown' | 'not_applicable';
    counts: Partial<Record<'partitions' | 'hopeless' | 'offline' | 'under_min' | 'acks_all_refused' | 'at_mercy' | 'acks_all_topics' | 'already' | 'out_of_isr' | 'reassigning' | 'unread' | 'leaders' | 'leaders_stuck' | 'group_coordinators' | 'txn_coordinators', number>>;
  };
  /** Absent when the quorum is not read; `last` (the active controller is in the unit) is absent with it. */
  quorum?: ReadyQuorum;
  last?: boolean;
  stopped?: ReadyStopped[];
  late?: ReadyLate[];
  /** Absent when no partition is held, or a minimum is not read. */
  margin?: { left: number; min: number; factor: number };
  /** Absent without offsets; `unread` also when one lag is not known. */
  groups?: number;
  unread?: number;
  /** With `wider` only. */
  machine?: ReadyWider;
  rack?: ReadyWider;
  /** With `others` only; `takes` (partitions it would lead) is absent when the server does not say it. */
  others?: { broker: number; copies: number; late: number; takes?: number }[];
  /** With `topics` only, and absent from a server that does not say it. */
  topics?: { topic: string; here: number; leaders: number; leaders_stuck?: number; takers?: number[]; under_min: number; groups?: { id: string; unread?: number; coordinated?: boolean }[] }[];
  /** Those past the bound of the server. */
  topics_more?: number;
}

export interface ReadyQuorum {
  voters: number[];
  left: number[];
  /** Voters that run nobody knows where; `kept` is absent when they decide. */
  unknown?: number[];
  need: number;
  kept?: boolean;
  leader?: number;
}
export interface ReadyStopped {
  broker: number;
  /** ms; absent when no event dates it. */
  since?: number;
}
export interface ReadyLate {
  broker: number;
  partitions: number;
  first: string;
  since?: number;
  missing_bytes?: number;
  end_ms?: number;
}
export interface ReadyWider {
  brokers: number[];
  state: ReadyVerdict;
  last?: boolean;
}
export type ReadyUnit = { broker: string } | { machine: string } | { rack: string };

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
  restartReady: (c: string, unit: ReadyUnit, s?: AbortSignal, more: { wider?: boolean; others?: boolean; topics?: boolean } = {}) =>
    get<RestartReady>(`/clusters/${enc(c)}/restart-ready`, { ...unit, wider: more.wider ? 'true' : undefined, others: more.others ? 'true' : undefined, topics: more.topics ? 'true' : undefined }, s),
  leadershipAway: (c: string, s?: AbortSignal) => get<LeadershipAway>(`/clusters/${enc(c)}/leadership-away`, {}, s),
};
