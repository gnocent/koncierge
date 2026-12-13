// Types and calls of the domain "alerts" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import type { LagContext, LagTrend } from './groups';
import { enc, get, post, send } from './http';

export type EventSeverity = 'info' | 'warn' | 'severe';

/** One entry of the journal: what changed between ts_lo and ts_hi. */
export interface StoredEvent {
  id: number;
  ts_lo: number;
  ts_hi: number;
  type: string;
  severity: EventSeverity;
  subject: string;
  details: Record<string, unknown>;
  /** The rules of alerts.events that notified for it; absent when none did. */
  notified?: NotifiedRule[];
}

/** A rule of alerts.events that notified for an event, and the channels it went to. */
export interface NotifiedRule {
  rule: string;
  channels: { kind: 'webhook' | 'mail'; team?: string }[];
  /** On a line that sums up events: how many of them the rule notified for. */
  events?: number;
}

/** What one capture saw of one type. */
export interface EventGroup {
  ts_lo: number;
  ts_hi: number;
  type: string;
  severity: EventSeverity;
  count: number;
  subject: string;
  /** The rules of alerts.events that notified for events of the line; absent when none did. */
  notified?: NotifiedRule[];
}

export interface EventQuery {
  types?: string;
  severities?: string;
  subject?: string;
  q?: string;
}

/** A figure of a diagnosis, with the screen it comes from. */
export interface AlertFact {
  label: string;
  value: string;
  link?: string;
}

export interface AlertLink {
  label: string;
  path: string;
}

/** What Koncierge knows of an alert when it is confirmed; the words are the server's, in English. */
export interface AlertDiagnosis {
  summary?: string;
  facts?: AlertFact[];
  links?: AlertLink[];
  /** It did not finish in time. */
  unavailable?: boolean;
}

/** What the assistant said of an alert, in Markdown; pending while it is being written. */
export interface AlertComment {
  text?: string;
  model: string;
  at?: number;
  links?: AlertLink[];
  pending?: boolean;
}

/** What a channel received of an episode (`/alerts`). `error` is a class, never the text of an error. */
export interface AlertDelivery {
  channel: string;
  /** First successful send, ms; 0 when the channel never received it. */
  first: number;
  last: number;
  sent: number;
  /** The reminders of this channel that named the alert. */
  reminders: number;
  error?: string;
  error_since?: number;
  /** When the message that failed is tried again, and how many tries were made. */
  next_try?: number;
  tries?: number;
  /** When the channel next repeats the alert, while nobody has taken it. */
  next_reminder?: number;
}

export type EpisodeStatus = 'not_seen' | 'seen' | 'taken' | 'closed';

/** One opening of an alert: from the moment the problem lasted the minimal duration to its end. */
export interface AlertEpisode {
  id: number;
  /** `a-<id>`, how the page names it. */
  ref: string;
  cluster: string;
  alert: string;
  kind: string;
  severity: EventSeverity;
  subject?: string;
  /** With one episode only. */
  items?: string[];
  total: number;
  total_peak: number;
  opened: number;
  /** When the first message was queued; 0: nothing was sent. */
  notified: number;
  /** 0 while it goes on. */
  closed: number;
  /** `rule_cut` when its rule was cut (taken out, or cut in the environment of the cluster) while the problem went on: nothing was sent, not even its end. */
  closed_by?: 'rule_cut';
  status: EpisodeStatus;
  /** It closed and nobody took it. */
  resolved_alone: boolean;
  taken?: { by: string; at: number; note?: string };
  seen: { user: string; at: number }[];
  deliveries: AlertDelivery[];
  /** With one episode only. */
  diagnosis?: AlertDiagnosis;
  comment?: AlertComment;
  /** The episode of the alert this one was linked to when it opened (it coincides with it, it is not caused by it), and how many of its objects touch it. */
  root?: number;
  root_touch?: number;
  root_of?: number;
  /** On a root, the episodes linked to it; with one episode only. */
  linked?: EpisodeLinked[];
}

/** An episode linked to a root, as the root says it. */
export interface EpisodeLinked {
  episode: number;
  alert: string;
  kind: string;
  subject?: string;
  touch: number;
  of: number;
  taken: boolean;
  /** 0 while it goes on. */
  closed: number;
}

/** The link of a linked alert: its root and the channels its start was held back from. */
export interface AlertLink {
  root: string;
  root_episode: number;
  root_kind: string;
  root_subject?: string;
  touch: number;
  of: number;
  held: string[];
  held_more: string[];
  /** The root is gone. */
  ended: boolean;
  /** When the root ended (ms), if it did and it is known. */
  root_ended?: number;
}

/** What a root says of its links: its brokers, the window of the links (ms) and the channels its start was queued on. */
export interface AlertRootInfo {
  brokers: number[];
  from: number;
  to: number;
  channels: string[];
}

/** An alert linked to a root, as the root says it. */
export interface AlertLinked {
  alert: string;
  episode?: number;
  kind: string;
  subject?: string;
  touch: number;
  of: number;
  held: string[];
  taken: boolean;
}

/** A problem followed, and what was sent about it. */
export interface FollowedAlert {
  cluster: string;
  id: string;
  kind: string;
  severity: EventSeverity;
  subject?: string;
  items?: string[];
  total: number;
  since: number;
  notified?: number;
  gone?: number;
  diagnosis?: AlertDiagnosis;
  comment?: AlertComment;
  /** Since when it shows more than what was told. */
  worse?: number;
  /** A silence covers it: nothing is sent, the page shows it. */
  silenced?: boolean;
  /** An operation declared on the cluster expects it: nothing is sent, the page shows which one. */
  expected?: { operation: number; kind?: string };
  /** Absent while the problem has not lasted the minimal duration. */
  episode?: AlertEpisode;
  /** An alert of the lag (growing_lag, stopped_with_lag, retention_risk): what the live problem says of each group it names. Absent for the others and when the cluster says nothing. */
  lag?: AlertLag[];
  /** Absent when the alert is linked to no root. */
  link?: AlertLink;
  /** On a root: the alerts linked to it. */
  linked?: AlertLinked[];
  /** On a root with linked alerts: its brokers, the window of the links (ms) and the channels its start was queued on. */
  root_info?: AlertRootInfo;
}

/** One group of an alert of the lag, as the live problem says it: the slope, since when it rises, the time to empty, and what coincides with the rise. Nothing of it is kept. */
export interface AlertLag {
  name: string;
  trend?: LagTrend;
  /** (production - reading) over production, %; positive: the lag rises. Absent when nothing is produced. */
  net_pct?: number;
  since?: number;
  drain_ms?: number;
  /** The hour it empties at: the date of the reading of the offsets plus `drain_ms`. */
  drain_at?: number;
  /** Nothing reads the group: « no reading », not the net speed. */
  stopped?: boolean;
  lag_context?: LagContext;
}

export interface AlertSilence {
  id: number;
  cluster: string;
  object?: string;
  until: number;
  author: string;
  reason?: string;
  created: number;
}

/** One day of a channel: the alerts first sent in it (no reminders) and whether a failure still going on covers it. 24 h sliding, the last one ends at the answer. */
export interface ChannelDay {
  sent: number;
  failing: boolean;
}

/** A channel with what it is set to (alerts.notify), where it goes with no secret, and how it fails. */
export interface ChannelSetting {
  channel: string;
  kind: 'webhook' | 'mail';
  team?: string;
  destination: string;
  min_severity: EventSeverity;
  /** The interval of its reminders; 0 for none. */
  reminder_ms: number;
  /** The shape of the message of a webhook; a mail has none that matters. */
  type: ChannelType;
  /** The cap of messages per hour; 0 for none. */
  max_per_hour: number;
  /** The names of the headers that the channel sends, never their values. */
  header_names: string[] | null;
  /** The paths of their files and the template: for a super administrator only. */
  header_files?: Record<string, string>;
  template?: string;
  /** What the cap kept, told by one digest at `until` (ms). Absent: nothing. */
  capped?: { n: number; until: number };
  failing?: { since: number; reason: string; not_reached: number };
  /** The 7 last days, the oldest first. */
  days?: ChannelDay[];
}

/** The preview of a type: the body, or what is wrong with the template (its code, its line, the variable, the known ones). */
export interface ChannelPreview {
  body?: string;
  code?: string;
  line?: number;
  variable?: string;
  known?: string[];
}

export type ChannelType = 'generic' | 'teams' | 'mattermost' | 'template';

export interface AlertList {
  items: FollowedAlert[] | null;
  silences: AlertSilence[] | null;
  channels: string[];
  /** How long a problem lasts before it is an alert, ms. */
  min_duration_ms: number;
  channel_settings: ChannelSetting[] | null;
  /** The base of the links of the messages; empty when none is set. */
  public_url: string;
}

export interface AlertHistory {
  episodes: AlertEpisode[] | null;
  from: number;
  to: number;
  /** More matched than the 500 given. */
  truncated: boolean;
}

/** What a try of a channel came to; `reason` is a class. */
export interface ChannelTrial {
  ok: boolean;
  duration_ms: number;
  reason?: 'timeout' | 'refused' | 'dns' | 'tls' | 'status' | 'smtp' | 'config' | 'other';
  detail?: string;
}

/** A threshold of alerts.rules that is about a cluster (internal/clusters/rules.go). */
export interface ClusterRule {
  name: string;
  /** Absent in the answers of before the replay; the rules on events are `ClusterEventRule`. */
  kind?: 'threshold';
  /** `<scope>.<metric>`, such as broker.process_cpu. */
  metric: string;
  op: '<' | '<=' | '>' | '>=';
  /** In the unit of the metric. */
  value: number;
  unit: string;
  /** How long it must hold, ms; 0 at once. */
  for: number;
  severity: 'info' | 'warn' | 'severe';
  /** The brokers, or the hosts that run them, it is limited to; absent for all. */
  brokers?: number[];
  /** The regular expression that the name of a host, group or topic must match; absent for all. */
  match?: string;
  /** The regular expression that sets aside the objects whose name it finds; absent for none. */
  except?: string;
  /** The environments (and `undeclared`) where the rule is not followed; absent for none. */
  off_in?: string[];
  /** A relative rule: `value` is a variation in % from the same measure an hour (`1h`) or a day (`1d`) earlier, or from the median of the other brokers of the rack (`peers`, a metric of brokers). */
  vs?: '1h' | '1d' | 'peers';
  /** A relative rule: the reference, in `unit`, under which it says nothing; absent without one. */
  floor?: number;
  /** The conditions added to the main one (2 at most), absent for none: all must hold at once on the same object, each an absolute value of its own metric. */
  and?: RuleAnd[];
  /** The clusters it is limited to, those the reader sees, this one first; absent for the rules of all clusters. */
  clusters?: string[];
  /** The state now: crossed since `since` (ms, absent when unknown; `since_before` when it began before that date) by `objects` objects, or calm. */
  state_now?: { state: 'calm' | 'crossed'; since?: number; since_before?: boolean; objects: number };
  /** What it would have done over the history kept. */
  replay?: RuleReplay;
}

/** A condition added to the main one of a rule (alerts.rules[].and), its value in `unit`. */
export interface RuleAnd {
  metric: string;
  op: '<' | '<=' | '>' | '>=';
  value: number;
  unit: string;
}

/** A rule of alerts.events (internal/clusters/rules.go). */
export interface ClusterEventRule {
  name: string;
  kind: 'event';
  types: string[];
  match?: string;
  /** The regular expression that sets aside the events whose object it finds; absent for none. */
  except?: string;
  /** The environments (and `undeclared`) where the rule is not followed; absent for none. */
  off_in?: string[];
  severity: 'info' | 'warn' | 'severe';
  /** The clusters it is limited to, those the reader sees, this one first; absent for the rules of all clusters. */
  clusters?: string[];
  replay?: RuleReplay;
}

/** How often a rule would have sounded over the history kept: `pending` until the cluster has made it (ask again). */
export interface RuleReplay {
  state: 'ok' | 'pending' | 'unreplayable' | 'failed';
  /** `no_series` (unreplayable): the metric keeps no series to play it on. For `failed`, the cause (`timeout`, or the error). */
  reason?: string;
  /** `unreplayable`: the added condition whose metric keeps no series, when it is that one that blocks; absent when it is the metric of the rule. */
  metric?: string;
  /** A rule that has added conditions: what its main condition alone would have done over the same history ("1 time instead of 9"). */
  alone?: { count: number; total_ms: number };
  /** The latest 50, the most recent first. For a rule on events an episode is a batch, one notification. */
  episodes?: {
    start: number;
    /** Absent when it was not over at the end of the history. */
    end?: number;
    duration_ms: number;
    objects: number;
    top: string;
    /** A threshold: how far `top` went beyond it at its furthest, in % for a relative rule, else in the unit of the metric. */
    worst?: number;
    /** A rule on events: the events of the batch. */
    events?: number;
  }[];
  /** How many episodes in all. */
  count?: number;
  total_ms?: number;
  /** The history that was read, ms. */
  from?: number;
  to?: number;
  /** Its `for` is shorter than a slice of 5 minutes: it was played at 5, and may have sounded more. */
  coarse?: boolean;
  /** About more than 500 objects: only the 500 closest to the threshold were played. */
  capped?: boolean;
  /** A threshold that crossed at least once (a route that plays a draft or a shipped threshold): the curve of the object that was in the problem the most. */
  top?: RuleTop;
}

/** The curve of the most touched object of a replay, in the unit of the rule (the variation in % for a relative rule). */
export interface RuleTop {
  object: string;
  unit: string;
  /** [date in ms, value], one point per slice of 5 minutes, 4,320 at most. */
  points: [number, number][];
  /** The stretches during which the object was in the problem; `open` when it was not over at the end. */
  episodes: { start: number; end: number; open?: boolean }[];
}

/** The families of the problems that Koncierge recognises, in the order the screen shows them. */
export const SHIPPED_FAMILIES = ['brokers', 'replication', 'disk', 'consumers', 'topics', 'operations', 'ecosystem', 'koncierge'] as const;
export type ShippedFamily = (typeof SHIPPED_FAMILIES)[number];

/** A problem that Koncierge recognises, as the view of the rules of a cluster says it (internal/clusters/rules_shipped.go). */
export interface ShippedRule {
  kind: string;
  family: ShippedFamily;
  /** False for the problems that say Koncierge no longer sees the cluster, no longer records, or speaks to another cluster. */
  cuttable: boolean;
  default_off_in: string[];
  off_in: string[];
  /** It opens alerts on this cluster: not cut in its environment, not left out by alerts.exclude. */
  active: boolean;
  excluded: boolean;
  state: 'calm' | 'crossed';
  objects?: number;
  since?: number;
  /** The alerts that opened each of the last 15 days, the oldest first. */
  days: number[];
}

/** What watches a group on a cluster (`?group=`). */
export interface GroupCoverage {
  group: string;
  rules: { name: string; metric: string; op: string; value: number; unit: string; for: number; severity: string; crossed: boolean }[];
  shipped: { kind: string; active: boolean; crossed: boolean }[];
  silences: { id: number; until: number; scope: 'cluster' | 'kind' | 'group'; object?: string; reason?: string }[];
}

/** A shipped threshold (produce_failures, fetch_failures, file_descriptors), as the view of the rules of a cluster says it (`kind: "threshold"`, apart from `items`). */
export interface ShippedThreshold {
  kind: 'threshold';
  /** The name of the problem: also the `name` that `alerts.shipped` and the cards use. */
  name: string;
  family: ShippedFamily;
  cuttable: boolean;
  metric: string;
  op: '<' | '<=' | '>' | '>=';
  unit: string;
  severity: 'info' | 'warn' | 'severe';
  /** In force (settings), and by default (the definition); `for` in ms. */
  value: number;
  for: number;
  default_value: number;
  default_for: number;
  default_off_in: string[];
  off_in: string[];
  active: boolean;
  state: 'calm' | 'crossed';
  objects?: number;
  since?: number;
  /** The brokers of the cluster that give what the threshold is worked out from, out of `brokers`. */
  measured: number;
  brokers: number;
  /** What the rule in force would have done, and what the default would have (absent when they are the same). */
  replay?: RuleReplay;
  replay_default?: RuleReplay;
}

/** A card of the shipped rules is a shipped threshold, not a problem. */
export const isShippedThreshold = (r: ShippedRule | ShippedThreshold): r is ShippedThreshold => r.kind === 'threshold';

/** GET /clusters/{id}/rules. */
export interface ClusterRulesView {
  items: (ClusterRule | ClusterEventRule)[] | null;
  /** The environment of the cluster; empty when it declares none. */
  environment: string;
  /** A super administrator: whoever writes the rules. */
  can_write: boolean;
  shipped: ShippedRule[];
  /** The shipped thresholds (the route serves them in `shipped`, `kind: "threshold"`; the client sets them apart). */
  thresholds: ShippedThreshold[];
  coverage?: GroupCoverage;
  /** The cluster no longer answers: the date (ms) of its last reading. */
  silent_since?: number;
}

/** GET /rules/catalog: what the editor offers, whatever the cluster. */
export interface RuleCatalog {
  metrics: { name: string; scope: 'broker' | 'host' | 'group' | 'topic'; unit: string; series: boolean; relative: boolean; /** A metric of brokers: the rule may compare with the other brokers of the rack. */ peers: boolean }[];
  /** The environments, from the most to the least important, then `undeclared`. */
  environments: string[];
  shipped: { kind: string; family: ShippedFamily; cuttable: boolean; default_off_in: string[] }[];
}

/** A rule of `alerts.events` as the file writes it, in JSON; any other key is kept as it is. */
export interface EventSpec {
  name: string;
  types: string[];
  match?: string;
  except?: string;
  severity?: string;
  clusters?: string[];
  off_in?: string[];
  [key: string]: unknown;
}

/** A rule as `alerts.rules` writes it, in JSON (`for` is a duration such as `10m`); any other key is kept as it is. */
export interface RuleSpec {
  name: string;
  metric: string;
  op: string;
  value: number;
  vs?: string;
  floor?: number;
  for?: string;
  severity?: string;
  clusters?: string[];
  brokers?: number[];
  match?: string;
  except?: string;
  off_in?: string[];
  [key: string]: unknown;
}

export const alertsApi = {
  /** The journal summed up by capture and type; the next page is read up to `next`. */
  eventGroups: (c: string, from: number, to: number, q: EventQuery, s?: AbortSignal) =>
    get<{ items: EventGroup[] | null; next?: number }>(`/clusters/${enc(c)}/events/groups`, { from, to, ...q }, s),
  events: (c: string, from: number, to: number, q: EventQuery, limit: number, s?: AbortSignal) =>
    get<{ items: StoredEvent[] | null }>(`/clusters/${enc(c)}/events`, { from, to, ...q, limit }, s).then((r) => r.items ?? []),
  alerts: (cluster: string, s?: AbortSignal) => get<AlertList>('/alerts', { cluster }, s),
  /** The episodes that cover some of the period (ms), the latest to open first; `cluster` empty: those the person sees. */
  alertHistory: (cluster: string, from: number, to: number, s?: AbortSignal) => get<AlertHistory>('/alerts/history', { cluster, from, to }, s),
  /** One episode, closed ones included, with its objects, diagnosis and comment. */
  alertEpisode: (cluster: string, id: number, s?: AbortSignal) => get<AlertEpisode>(`/alerts/episodes/${id}`, { cluster }, s),
  /** Notes that the caller opened the detail: only the first time counts. */
  /** « Tout marquer comme vu »: every alert going on of the cluster, for the caller. */
  alertsSeenAll: (cluster: string) => post<{ marked: number }>('/alerts/seen', { cluster }),
  alertSeen: (id: number) => post<{ first: boolean }>(`/alerts/episodes/${id}/seen`, {}),
  /** Takes charge of alerts, with a word; an operator of the cluster. */
  alertTake: (body: { cluster: string; ids: number[]; note: string }) => post<{ taken: number }>('/alerts/take', body),
  /** Sends a message marked as a trial to a channel. */
  channelPreview: (type: ChannelType, template?: string) => post<ChannelPreview>('/alerts/channels/preview', { type, template }),
  channelTest: (channel: string) => post<ChannelTrial>('/alerts/channels/test', { channel }),
  silence: (body: { cluster: string; object: string; minutes: number; reason: string }) => post<{ id: number; until: number }>('/alerts/silences', body),
  silenceEnd: (id: number) => send<void>('DELETE', `/alerts/silences/${id}`),
  /** The thresholds of alerts.rules that are about the cluster, to draw on its curves. */
  rules: (c: string, s?: AbortSignal) =>
    get<{ items: (ClusterRule | ClusterEventRule)[] | null }>(`/clusters/${enc(c)}/rules`, {}, s).then((r) =>
      (r.items ?? []).filter((x): x is ClusterRule => x.kind !== 'event'),
    ),
  /** The view of the rules of a cluster: the rules, the shipped problems, its environment, whether the caller writes; with `group`, what watches that group. */
  // The shipped thresholds (`kind: threshold`) are not drawn by the cards of the problems: they have their own cards (step 19 of D2b).
  rulesView: (c: string, group?: string, s?: AbortSignal) =>
    get<Omit<ClusterRulesView, 'shipped' | 'thresholds'> & { shipped: (ShippedRule | ShippedThreshold)[] | null }>(`/clusters/${enc(c)}/rules`, { group }, s).then((v) => ({
      ...v,
      shipped: (v.shipped ?? []).filter((x): x is ShippedRule => x.kind !== 'threshold'),
      thresholds: (v.shipped ?? []).filter((x): x is ShippedThreshold => x.kind === 'threshold'),
    })),
  /** The numbers of the brokers of a cluster at its last reading, for the editor of a rule to offer them (a rule may name a broker that is no longer there). */
  clusterBrokerIds: (c: string, s?: AbortSignal) => get<{ brokers?: { id: number }[] | null }>(`/clusters/${enc(c)}/brokers`, {}, s).then((r) => (r.brokers ?? []).map((b) => b.id).sort((a, b) => a - b)),
  /** The metrics, the environments and the shipped problems that the editor of the rules offers. */
  ruleCatalog: (s?: AbortSignal) => get<RuleCatalog>('/rules/catalog', {}, s),
  /** What a rule that is being written would have done over the history kept; `pending` until the cluster has made it. 400 `invalid_rule` with `field` and `field_code`; 429 `busy`. */
  ruleDraft: (c: string, rule: Partial<RuleSpec> | EventSpec) => post<RuleReplay>(`/clusters/${enc(c)}/rules/replay`, rule),
  /** The same route, the rules on events too, each with its replay (`pending` until the cluster has made it). */
  ruleReplays: (c: string, s?: AbortSignal) =>
    get<{ items: (ClusterRule | ClusterEventRule)[] | null }>(`/clusters/${enc(c)}/rules`, {}, s).then((r) => r.items ?? []),
};
