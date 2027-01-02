// Types and calls of the domain "platform" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import type { LanesRead } from './chronicle';
import { zoneName as zone } from '../localDate';
import { get, post, put, send } from './http';
import type { ActionBody } from './actions';

/** What sort of line it is, as the server decides (the page classes nothing): a gesture of Koncierge, a reading, a refusal, or a change the collection saw. */
export type AuditNature = 'gesture' | 'read' | 'denied' | 'change';

/** One line of the journal: a gesture (an entry of the journal) or, with `change_id`, a change that the collection saw (its id is 0). */
export interface AuditEntry {
  id: number;
  ts: number;
  actor: string;
  action: string;
  target?: string;
  details?: unknown;
  /** Absent from an answer that does not filter (an older server, a mock): the line then has no pastille. */
  nature?: AuditNature;
  family?: string;
  /** With habits=1: outside the usual hours of its account; absent when the account is not judged. */
  off?: boolean;
  /** A change only: `<cluster>/<week>/<id>`, its place (`cursor`, what `cbefore` takes) and the gesture of Koncierge that explains it. */
  change_id?: string;
  cursor?: string;
  gesture?: number;
  /** A change of replicas only: the job of moves of Koncierge that sent the partition while it was alive (a correlation, not a proof), its kind, its target and who launched it. Absent: nothing says who moved it. */
  job?: number;
  job_kind?: string;
  job_target?: string;
  job_away?: number[];
  job_actor?: string;
}

/** The filters of a page of the journal, all applied by the server. */
export interface AuditQuery {
  habits?: 1;
  /** Minutes east of UTC: the hours of the habits. */
  tz?: number;
  show?: string;
  kind?: string[];
  actor?: string;
  object?: string;
  q?: string;
  from?: number;
  to?: number;
  cluster?: string[];
  platform?: string;
  /** "Mes actions" only: one way in. */
  via?: string;
  /** With the changes that the collection saw. */
  changes?: boolean;
  before?: number;
  cbefore?: string;
  limit?: number;
}

/** What the strip of time and the bars of the journal need (GET /audit/summary): counts of the entries that the same filters list. */
export interface AuditSummary {
  from: number;
  to: number;
  days: number;
  /** The period asked was longer than `days`: the counts cover the last `days` days only. */
  clamped: boolean;
  counts: boolean;
  /** Why nothing is counted: a text search, or the changes that no gesture explains. */
  no_counts?: 'text' | 'unknown';
  total: number;
  natures: Record<string, number>;
  families: Record<string, number>;
  actors: { name: string; count: number }[];
  clusters: { name: string; count: number }[];
  width: number;
  /** Where the columns start: ms east of UTC (the days of the viewer). */
  offset: number;
  /** The zone the columns are the days of: they are then all given, empty ones included, and each ends where the next starts. */
  zone?: string;
  columns: { start: number; total: number; natures: Record<string, number>; families?: Record<string, number> }[];
  retention: {
    gestures: { days: number; oldest?: number };
    changes: { cluster: string; days: number; oldest?: number; last_capture?: number; reachable: boolean }[];
  };
  missing?: string[];
}

export type Lang = 'fr' | 'en';

export type Theme = 'light' | 'dark' | 'auto';

/** Language and theme of the account (GET/PUT /api/v1/me/prefs). */
export interface Prefs {
  /** Absent when the account never chose (it may only say that the tour was offered). */
  lang?: Lang;
  theme?: Theme;
  /** The guided tour was offered to the account; never goes back to false. */
  tour_seen?: boolean;
}

/** Answer of GET /api/v1/session (the UI starts there) and of POST /api/v1/login. */
export interface SessionInfo {
  mode: 'none' | 'local' | 'ldap' | 'oidc';
  authenticated: boolean;
  user?: string;
  /** The role on the clusters that have none of their own for the person; absent when it has none there. */
  role?: 'reader' | 'operator';
  /** The caller reads the masked fields of messages in the clear (masking.exempt). */
  unmasked?: boolean;
  csrf?: string;
  /** The person is a super administrator (named in auth.super_admins): the settings are theirs. */
  super?: boolean;
  /** The rescue account is open on this server (directory mode, started with the bootstrap variable); told to a super administrator and to that account only. */
  rescue?: boolean;
  prefs?: Prefs;
  /** OIDC mode: the address of the identity provider, told even without a session (the sign-in button names it). */
  oidc_issuer?: string;
  /** Signed in: how the session was opened (`oidc`, `ldap`, `local`, `rescue`), the group that gave the role, the roles per cluster and when the session ends (ms). */
  signed_in_by?: string;
  role_group?: string;
  cluster_roles?: { cluster: string; role: string; group?: string }[];
  expires_ms?: number;
  /** Version of the server. */
  version: string;
  /** Date of the version in ms (the commit it was built from); with a session only, absent when the binary does not say. */
  built_ms?: number;
  /** Absent when the assistant is off; the models of the panel, the default first. */
  assistant?: { panel: boolean; mcp: boolean; dictation?: boolean; speech?: boolean; models?: { name: string; label: string }[] };
}

/** A personal token, which an assistant presents to /mcp. */
export interface ApiToken {
  id: number;
  name: string;
  created_ms: number;
  last_used_ms: number;
  expires_ms: number;
}

/** A platform access, the secret of a shared agent: never its secret, only what it may do. last_used_ms is 0 when it was never used. */
export interface PlatformAccess {
  id: number;
  name: string;
  groups: string[];
  allowed_ips: string[];
  created_ms: number;
  created_by: string;
  last_used_ms: number;
}

/** One bootstrap address as the check of the assistant "Add a cluster" found it (internal/clustercheck). */
export interface AddressLine {
  address: string;
  state: 'ok' | 'unknown_host' | 'refused' | 'timeout' | 'invalid';
  cause?: string;
}

/** One file of the security settings as the check found it (internal/clustercheck). */
export interface FileLine {
  role: string;
  path: string;
  state: 'ok' | 'unreadable' | 'invalid' | 'expired' | 'outside_secrets_dir';
  cause?: string;
  expires?: string;
  subject?: string;
  expected_dir?: string;
}
export interface BrokerLine {
  id: number;
  address: string;
  rack?: string;
  state: 'ok' | 'unreachable';
  kind?: 'timeout' | 'refused' | 'unreachable' | 'tls' | 'sasl' | 'other';
  cause?: string;
  duration_ms: number;
}
export interface SecurityCheck {
  files: FileLine[];
  connection?: { state: 'ok' | 'failed'; kind?: string; cause?: string; cluster_id?: string };
  brokers?: BrokerLine[];
}
/** The lines to copy that the step `commands` gives (internal/clustercheck/commands.go): account only for a SCRAM user; the files say <password>, never a secret. */
export interface CommandsCheck {
  account?: { file: string; command: string };
  connection: { prepare: string; file: string; command: string };
}
/** One thing Koncierge reads: missing carries the kafka-acls command that grants it, unknown says it could not be proved. */
export interface RightTile {
  code: 'topics' | 'groups' | 'broker_configs' | 'topic_configs' | 'acls' | 'log_dirs' | 'messages';
  /** `partial` and `none` only for the tile `messages`: readable on `have` of `of` topics, or no topic visible to it. */
  state: 'ok' | 'missing' | 'unknown' | 'partial' | 'none';
  cause?: string;
  command?: string;
  have?: number;
  of?: number;
}

/** One agent of metrics as the check read it (internal/clustercheck/metrics.go); null when the cluster has no metrics section. */
export interface AgentLine {
  id: number;
  address: string;
  state: 'ok' | 'http_error' | 'unreachable' | 'no_metrics';
  cause?: string;
  metrics?: number;
}
/** What the add of a cluster would weaken (config.Weakening). */
export interface Weakening {
  kind: string;
  section: string;
  detail: string;
  needs_password?: boolean;
}
export interface AddPlan {
  id: string;
  weaker: Weakening[];
  needs_password: boolean;
}


export const platformApi = {
  list: () => get<PlatformAccess[]>('/platform-accesses'),
  /** The secret is in this answer and nowhere else. */
  create: (name: string, groups: string[], allowed_ips: string[]) => post<PlatformAccess & { secret: string }>('/platform-accesses', { name, groups, allowed_ips }),
  revoke: (id: number) => send<void>('DELETE', `/platform-accesses/${id}`),
  /** A page of the journal under filters: gestures, and the changes with `changes`. */
  auditList: (q: AuditQuery, s?: AbortSignal) => get<AuditEntry[] | null>('/audit', { ...q, changes: q.changes ? 1 : undefined, zone: zone() }, s).then((r) => r ?? []),
  /** The rows of the gestures over every cluster, 30 days at the most. */
  auditGestures: (q: Record<string, string | number | string[] | undefined>, mine: boolean, s?: AbortSignal) => get<AuditGestures>(mine ? '/audit/gestures/mine' : '/audit/gestures', { ...q, zone: zone() }, s),
  /** The alerts, events and operations of every cluster where the caller has a role, and what followed one gesture. */
  auditAround: (q: { from: number; to?: number; entry?: number }, s?: AbortSignal) => get<AuditAround>('/audit/around', q, s),
  auditGesture: (entry: number, s?: AbortSignal, mine?: boolean) => get<AuditGestureDetail>(`/audit/gestures/${entry}`, { mine: mine ? 1 : undefined }, s),
  /** "Mes actions": open to every account. */
  /** The counts under the filters of the list (no page): the strip of time, the bars, the retention. */
  auditSummary: (q: AuditQuery, mine: boolean, s?: AbortSignal) => get<AuditSummary>('/audit/summary', { ...q, limit: undefined, before: undefined, cbefore: undefined, changes: q.changes ? 1 : undefined, mine: mine ? 1 : undefined, tz: -new Date().getTimezoneOffset(), zone: zone() }, s),
  auditMine: (q: AuditQuery, s?: AbortSignal) => get<AuditEntry[] | null>('/audit/mine', { ...q, changes: undefined, zone: zone() }, s).then((r) => r ?? []),
};

export const sessionApi = {
  get: () => get<SessionInfo>('/session'),
  login: (user: string, password: string) => post<SessionInfo>('/login', { name: user, password }),
  logout: () => post<void>('/logout'),
  changePassword: (old: string, nw: string) => put<void>('/me/password', { old, new: nw }),
  savePrefs: (lang: Lang, theme: Theme) => put<void>('/me/prefs', { lang, theme }),
  /** Only the tour: the server keeps the language and the theme it has. */
  saveTourSeen: () => put<void>('/me/prefs', { tour_seen: true }),
  tokens: () => get<ApiToken[]>('/me/tokens'),
  createToken: (name: string) => post<ApiToken & { token: string }>('/me/tokens', { name }),
  revokeToken: (id: number) => send<void>('DELETE', `/me/tokens/${id}`),
};

/** The colour of a source, of a cluster, of the pastille: none is grey (nothing to judge). */
export type HealthLevel = 'none' | 'ok' | 'warn' | 'bad';
export type HealthSource = 'metadata' | 'offsets' | 'metalog' | 'agents' | 'connect' | 'registry';
export type HealthState = 'ok' | 'late' | 'partial' | 'denied' | 'failing' | 'never' | 'lost' | 'off' | 'sim' | 'blocked';
/** Why Koncierge sees less than it should: three causes, told apart. */
export type HealthCause = 'broker_mute' | 'source_denied' | 'server_down';

export interface HealthRight {
  operation: string;
  resource: string;
}

/** One agent of collection (a square of the row of the source "agents"): ok, silent (it does not answer), denied (it refuses the credentials) or never (not tried yet). */
export interface HealthAgent {
  name: string;
  state: 'ok' | 'silent' | 'denied' | 'never';
}

/** The state of one source of one cluster (GET /api/v1/koncierge/health). */
export interface HealthCell {
  source: HealthSource;
  state: HealthState;
  level: HealthLevel;
  cause?: HealthCause;
  /** Every cause that holds, the first being `cause`: a refused source and a mute broker can hold together, and neither hides the other. */
  causes?: HealthCause[];
  /** Age of the last reading that came; -1 when none. */
  age_ms: number;
  every_ms?: number;
  paced_ms?: number;
  /** The ages from which the source is late, then very late, as the server judges them; absent without a rhythm. */
  warn_after_ms?: number;
  bad_after_ms?: number;
  failures?: number;
  right?: HealthRight;
  rights?: HealthRight[];
  muted?: number[];
  silent?: number;
  total?: number;
  /** The agents one by one (the source "agents"), in the order of the cluster. */
  agents?: HealthAgent[];
  err?: string;
  last_at_ms?: number;
  last_ok_at_ms?: number;
}

export interface HealthCluster {
  id: string;
  name: string;
  sim?: boolean;
  lost?: boolean;
  level: HealthLevel;
  cells: HealthCell[];
}

export interface HealthVerdict {
  level: HealthLevel;
  /** ok, resources, main_<state> (red), source_<state> (orange). */
  code: string;
  phrase: string;
  cluster?: string;
  source?: HealthSource;
}

export interface HealthErrorGroup {
  cluster: string;
  source: HealthSource;
  motif: string;
  sample: string;
  count: number;
  first_at: number;
  last_at: number;
}

export interface HealthResources {
  at: number;
  heap_bytes: number;
  sys_bytes: number;
  goroutines: number;
  volume_known: boolean;
  volume_total: number;
  volume_free: number;
  used_ratio: number;
  /** Absent when the sums cover only the clusters of the reader. */
  meta_bytes?: number;
  per_day_bytes: number;
  growth_7d_bytes: number;
  /** What can be said of the day the volume is full, the purge counted; absent when the volume cannot be measured. */
  projection?: 'days' | 'never' | 'early' | 'empty';
  /** Days the free room lasts; -1 unless `projection` is "days". */
  projection_days: number;
  /** projection_days is an upper bound. */
  projection_at_most?: boolean;
  /** What the history alone settles at; absent when nothing is written or it is too early to say. */
  settles_bytes?: number;
  /** What Koncierge keeps for the clusters listed (and its own base when `scope` is "all"). */
  own_bytes: number;
  scope: 'all' | 'yours';
  /** The colour of the volume alone, without the writes refused. */
  volume_level: HealthLevel;
  level: HealthLevel;
  reasons?: string[];
  clusters?: { id: string; week_bytes: number; marks_bytes: number; per_day_bytes: number; weeks?: { key: string; bytes: number }[]; store_error?: string; disk_full?: boolean }[];
}

/** One file of the preview of the diagnostic bundle. */
export interface DiagnosticFile {
  name: string;
  summary: string;
  size: number;
  content: string;
  truncated?: boolean;
}

/** The preview of the diagnostic bundle (GET /api/v1/koncierge/diagnostic), before the zip is produced. */
export interface DiagnosticPreview {
  /** The bundle that the preview shows: the download with this id is that very file. */
  id: string;
  name: string;
  clear: string;
  files: DiagnosticFile[];
  left: string[];
  size: number;
  zipped: number;
}

/** The address that downloads the bundle of a preview (its id), the very file that was shown. */
export const diagnosticUrl = (id: string) => `/api/v1/koncierge/diagnostic?download=1&id=${encodeURIComponent(id)}`;

/** The age of a source over the last hour (GET /api/v1/koncierge/health/curve), held in memory by the server. */
export interface HealthCurve {
  cluster: string;
  source: HealthSource;
  started_at: number;
  /** The two limits of the age of the source; 0 when it has no rhythm. */
  warn_after_ms: number;
  bad_after_ms: number;
  points: { at: number; age_ms: number }[];
}

/** Whether Koncierge manages to watch, never whether a cluster is well. Everything is "since the start" of the server. */
export interface KonciergeHealth {
  at: number;
  started_at: number;
  verdict: HealthVerdict;
  clusters: HealthCluster[];
  resources: HealthResources;
  errors: HealthErrorGroup[];
}

/** What is known of one right of Koncierge: held, missing, held for some of the objects seen only (partial), or not established (unknown, which is never "missing"). */
export type RightState = 'granted' | 'missing' | 'partial' | 'unknown';
/** What is known of one function: every right held, a right missing or partial, every right missing, a right that is not established, or a service that the cluster does not use. */
/** `shut`: a gesture that the configuration of the cluster closed on purpose (counted apart, never a degradation). */
export type FunctionState = 'complete' | 'degraded' | 'closed' | 'unknown' | 'off' | 'shut';

export interface RightNeed {
  operation: string;
  resource: string;
  /** The name of a topic when the right is on that topic alone; absent for all (`*`). */
  name?: string;
  state: RightState;
  /** How the right is known: authorized (the brokers list it) or refused (the collection met a refusal). */
  evidence?: 'authorized' | 'refused';
  /** For a right on a set of objects: how many of the objects seen hold it. */
  have?: number;
  of?: number;
}

export interface FunctionRights {
  id: string;
  group: 'read' | 'write' | 'service';
  state: FunctionState;
  needs: RightNeed[];
  /** The lines of kafka-acls that grant what is missing. */
  copy?: string[];
}

/** One distinct right of a cluster, with the functions that ask it: what lacks first. */
export interface RightView extends RightNeed {
  functions: string[];
  copy?: string[];
}

export interface ClusterRights {
  id: string;
  name: string;
  sim?: boolean;
  /** The gestures are open on this cluster (its configuration). */
  actions: boolean;
  /** The last reading of the authorized operations (ms), 0 when never. */
  read_at: number;
  err?: string;
  /** What kind of failure `err` is: the brokers did not answer in time, or the reading kept lacks a part (the last complete one stays). */
  err_kind?: 'timeout' | 'partial';
  /** False when the brokers cannot be asked at all. */
  readable: boolean;
  next_at?: number;
  /** When "recheck now" is allowed again (ms). */
  refresh_at?: number;
  groups_asked: number;
  groups_total: number;
  topics: number;
  counts: { complete: number; degraded: number; closed: number; unknown: number; shut: number };
  functions: FunctionRights[];
  missing: { operation: string; resource: string; name?: string }[];
  copy: string[];
  rights: RightView[];
  /** The Kafka account of Koncierge and whether the brokers hold it in super.users: told to a super administrator only; absent when not known. */
  account?: string;
  super_user?: boolean;
}

/** What the account of Koncierge may do on each cluster, as the brokers say it (GET /api/v1/koncierge/rights). */
export interface KonciergeRights {
  at: number;
  every_s: number;
  clusters: ClusterRights[];
}

export const platformBaseApi = {
  /** Checks the addresses of a cluster that is not saved yet; nothing is written. */
  checkClusterAddresses: (bootstrap: string[]) => post<AddressLine[]>('/clusters/check', { step: 'addresses', cluster: { bootstrap } }),
  /** Checks the files, the connection and each broker of a cluster that is not saved yet; the password is that of the caller. */
  checkClusterSecurity: (cluster: Record<string, unknown>, current_password: string) =>
    post<SecurityCheck>('/clusters/check', { step: 'security', cluster, current_password: current_password || undefined }),
  /** The commands of the tools of Kafka that make the account and redo the connection; opens no file, asks for no password. */
  checkClusterCommands: (cluster: Record<string, unknown>) => post<CommandsCheck>('/clusters/check', { step: 'commands', cluster }),
  /** What the account of the client may read, tile by tile. */
  checkClusterRights: (cluster: Record<string, unknown>, current_password: string) =>
    post<RightTile[]>('/clusters/check', { step: 'rights', cluster, current_password: current_password || undefined }),
  /** What each broker's agent of metrics answers (null without a metrics section). */
  checkClusterMetrics: (cluster: Record<string, unknown>, current_password: string) =>
    post<AgentLine[] | null>('/clusters/check', { step: 'metrics', cluster, current_password: current_password || undefined }),
  /** What the add would do (the id drawn, what it weakens); nothing is written. */
  planCluster: (cluster: Record<string, unknown>) => post<AddPlan>('/clusters', { cluster, dry_run: true }),
  /** Adds a cluster to the settings: 202 with its id, and whether Koncierge restarts by itself to take it in. */
  addCluster: (cluster: Record<string, unknown>, proof: { confirmed?: Weakening[]; current_password?: string } = {}) =>
    post<{ id: string; restart: boolean }>('/clusters', { cluster, ...(proof.confirmed?.length ? { confirm_weaker: true, confirmed: proof.confirmed } : {}), current_password: proof.current_password || undefined }),
  /** A plan that the assistant prepared, for the form of its page. */
  assistantPlan: (id: string) => get<{ cluster: string; kind: string; body: ActionBody }>(`/assistant/plans/${encodeURIComponent(id)}`),
  /** The journal of a cluster, the latest first, older than the entry `before`. */
  /** The health of Koncierge itself, for the clusters where the caller has a role. */
  konciergeHealth: (s?: AbortSignal) => get<KonciergeHealth>('/koncierge/health', {}, s),
  /** The last hour of the age of one source of one cluster. */
  konciergeCurve: (cluster: string, source: HealthSource, s?: AbortSignal) => get<HealthCurve>('/koncierge/health/curve', { cluster, source }, s),
  /** The preview of the diagnostic bundle, without the files in left (super administrators only). */
  konciergeDiagnostic: (left: string[], s?: AbortSignal) => get<DiagnosticPreview>('/koncierge/diagnostic', { left: left.join(',') }, s),
  /** What the account of Koncierge may do on each cluster, from memory (the brokers are asked once an hour). */
  konciergeRights: (s?: AbortSignal) => get<KonciergeRights>('/koncierge/rights', {}, s),
  /** Asks the brokers of one cluster now, and tells the collection to ask again for what it stopped asking for (super administrators only; once a minute). */
  konciergeRightsRefresh: (cluster: string) => post<KonciergeRights>('/koncierge/rights/refresh', { cluster }),
};

/** `/audit/gestures/{entry}`: one gesture and what it changed. */
/** `/audit/around`: the three thin lanes of the Audit; `away` are the clusters not read in time. */
export interface AuditAround {
  from: number;
  to: number;
  step_ms: number;
  events: LanesRead['events'];
  alerts: (LanesRead['alerts'][number] & { cluster: string })[];
  operations: (LanesRead['operations'][number] & { cluster: string })[];
  gaps: LanesRead['gaps'];
  away: string[];
  partial?: boolean;
  links: { to: 'event' | 'alert'; id: string | number; link: 'established' | 'time' }[];
}

export interface AuditGestureDetail {
  entry: { id: number; ts: number; actor: string; action: string; target?: string; cluster?: string; leaders?: 'balance' | 'away' };
  result: 'done' | 'partial' | 'failed' | 'denied' | 'unknown';
  change?: { of: string; columns?: { name: string; before: string | null; after: string | null; hit: boolean }[]; rest?: number };
}

/** `/audit/gestures`: the rows of the gestures of a period over every cluster, and what stands at their head. */
export interface AuditGestures {
  from: number;
  to: number;
  step_ms: number;
  total: number;
  natures: Partial<Record<'gesture' | 'read' | 'denied' | 'failed' | 'unsure' | 'change', number>>;
  people: number;
  rows: AuditGestureRow[];
  rest?: { rows: number; total: number; denied: number; failed: number; unsure?: number; cells: AuditGestureCell[]; inner?: AuditGestureCell[] };
  missing?: string[];
  partial?: boolean;
  scope: 'all' | 'part' | 'clusters';
  own_logins: number;
  /** Both null for who does not read what bears on no cluster. */
  logins: { total: number; people: number } | null;
  rights: { total: number; entries: { id: number; to?: string }[] } | null;
  known_days: number;
  /** Null: nobody can be judged. */
  off: { entries: number; people: number; judged?: number } | null;
  /** The usual hours are being worked out: nothing is told of them yet. */
  habits?: 'computing';
  moment?: {
    from: number;
    to: number;
    actor: string;
    new: boolean;
    refused: number;
    refused_from?: number;
    entered?: { entry: number; at: number; ip?: string };
    gives?: { entry: number; at: number; to: string; by: string };
    then?: { entry: number; at: number; actor: string; action: string; target?: string; cluster?: string };
    links: { from: string; to: string; link: 'established' | 'time' }[];
    others: number;
  };
}

/** [at, total, failed, denied] */
export type AuditGestureCell = [number, number, number, number, number?];

export interface AuditGestureRow {
  /** An account, an object or a cluster ("": what bears on none). */
  key: string;
  kind?: string;
  total: number;
  denied: number;
  failed: number;
  unsure?: number;
  cells: AuditGestureCell[];
  /** Those inside the frame asked for, cut finer. */
  inner?: AuditGestureCell[];
  usual?: [number, number][];
  items: { id: number; change_id?: string; ts: number; actor: string; action: string; target?: string; cluster?: string; leaders?: 'balance' | 'away'; off?: boolean; rescue?: boolean; nature: 'gesture' | 'read' | 'denied' | 'failed' | 'change'; failed?: boolean; unsure?: boolean }[];
}
