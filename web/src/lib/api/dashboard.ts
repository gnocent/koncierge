// Types and calls of the domain "dashboard" (the custom board of the person signed in) of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, post, put, send } from './http';
import type { ChronicleItem } from './chronicle';
import type { CurvePoint, Flow, FlowCurve } from './flow';
import type { FleetItem, FleetLine, FleetTopology } from './home';

/** Which objects a block is about; `of` (readers only) names the topics whose readers are wanted. */
export interface DashboardSelection {
  mode: 'names' | 'pattern' | 'top' | 'readers' | 'all';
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
  object: 'cluster' | 'broker' | 'rack' | 'host' | 'topic' | 'group';
  selection: DashboardSelection;
  measure: string;
  reduce: 'each' | 'sum' | 'max';
  window: 'now' | '1h' | '6h' | '24h' | '72h' | '7d' | '15d';
  /** The forms of small multiples: one scale for every tile, or one for each. */
  scale?: 'shared' | 'own';
  /** The form line: the band of the usual (the same hour of the 7 previous days), for one series over 24 h or 7 d. */
  usual?: boolean;
  /** The form quadrant: the vertical axis (required) and the size of the points (optional), measures of the object. */
  measure_y?: string;
  measure_size?: string;
  /** The form parallel: the axes after the first one (`measure`), 2 to 5 measures of the object. */
  measures?: string[];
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
export interface DashboardPartial {
  measured: number;
  of: number;
  stopped: number;
}

export interface DashboardObject {
  name: string;
  /** The mean size of a message, bytes (`topic_rate`, `group_read`, live): for the bytes beside the rate; absent when not known. */
  mean_size?: number;
  value?: number;
  /** Set when `value` misses members of a folded object: it is then a floor. */
  value_partial?: DashboardPartial;
  at_least?: boolean;
  /** Why `level` is not ok (the form topology). */
  level_cause?: string;
  /** Unix seconds: where the curve really starts when it starts later than the window; absent when it starts with it. */
  since?: number;
  trend?: number;
  points?: CurvePoint[];
  /** The object has left the topology: no value, `last_at` is the date of its last point. */
  gone?: boolean;
  last_at?: number;
  /** For an indicator folded on the maximum of several objects: the name of the one that holds it. */
  of?: string;
  /** The rack of a broker (empty: no rack). */
  group?: string;
  /** Growth over the window (absent: unknown, e.g. a topic younger than the window). */
  growth?: number | null;
  /** 0 to 1: the share of the disk, or of the most loaded object. */
  share?: number;
  level?: 'ok' | 'warn' | 'bad' | 'mute';
  /** The broker is stopped. */
  lost?: boolean;
  /** Saturation: the mount point of a machine's disk. */
  item?: string;
  /** Saturation: days before the disk is full on the trend, and when (unix ms). */
  days_left?: number;
  full_at?: number;
  status?: 'full_in' | 'insufficient_history' | 'lost' | 'stable' | 'unread';
}

/** The fil of a topic or a group: production, lecture and lag curves (FlowCurve: `null` = no measure) from `from` (unix s) by `step` s, and its first readers. */
export interface DashboardThread {
  /** See `DashboardObject.mean_size`. */
  mean_size?: number;
  from: number;
  step: number;
  produced: FlowCurve;
  readers: { name: string; state: string; read: FlowCurve; lag: FlowCurve; lag_now: number; /** The lag could not be read: `lag_now` is then 0. */ lag_unknown?: boolean }[];
  /** The readers beyond those listed. */
  more: number;
  /** The topic or the group is no longer known. */
  lost: boolean;
  /** For a group: the number of topics it reads. */
  topics: number;
}

/** The frise of the events of the cluster: five lanes (alerts, brokers, topics, operations, notes), always the five, whose items are those of the chronicle as they are (times in unix ms; the length of a stop is `details.down_ms` of a `broker_restarted`). */
export interface DashboardEvents {
  from: number;
  to: number;
  lanes: { key: 'alerts' | 'brokers' | 'topics' | 'operations' | 'notes'; items: ChronicleItem[] }[];
  /** The most recent only (see chronicle.Build). */
  partial: boolean;
}

/** One bar of the form partitions: a partition (or, packed, the first of a run of consecutive ones, `bytes` being the biggest of the run). */
export interface DashboardPartRow {
  id: number;
  bytes: number;
  /** A replica is out of the ISR (for a run: at least one partition of it). */
  under: boolean;
}

/** The partitions of a topic by identifier; `mean` is the mean size of a partition; `packed` (over 200 partitions) is the length of a run. */
export interface DashboardPartitions {
  parts: DashboardPartRow[];
  mean: number;
  packed?: number;
  /** The identifier of the last partition, when packed (the last run is shorter). */
  last?: number;
  /** The measure over time (not at once): one row of values per range of partitions. */
  time?: DashboardPartitionsTime | null;
}

/** The partitions over time: `values[i]` is the series of the range `ranges[i]`, null for no measure. */
export interface DashboardPartitionsTime {
  measure: string;
  unit: string;
  from: number;
  step: number;
  ranges: { first: number; last: number }[];
  values: (number | null)[][];
}

/** The saturation of the disks: `followed` disks have a measure, `calm` of them are not listed (stable or falling). */
export interface DashboardSaturation {
  state: 'on' | 'off';
  /** `alerts.saturation_days`: the tone of a disk is `fillTone(days_left, days)`. */
  days: number;
  followed: number;
  calm: number;
  /** What is watched: the disk, the retention of a group, the descriptors of a broker, the memory of a machine. */
  limit?: 'disk' | 'retention' | 'fd' | 'memory';
  /** The fullest of the calm ones that `calm` counts, as many as a block can draw: status `stable`, no curve. */
  steady?: DashboardObject[];
}

/** A rack of the form topology: its machines and brokers, in the order of the drawing; `value` is its mean (absent: no measure). */
export interface DashboardRack {
  name: string;
  machines: string[];
  brokers: number;
  value?: number | null;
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

/** The grid of a block of the form heat or peaks: one row per object, `hours` columns of `step` seconds from `from` (unix s); a cell is null where nothing was measured. */
export interface DashboardHeat {
  from: number;
  step: number;
  hours: number;
  median: number;
  rows: { name: string; cells: (number | null)[]; gone?: boolean }[];
}

/** One cluster of a block of the form cluster_state: what the fleet shows of it, or the place of a cluster the caller no longer sees. */
export type DashboardClusterRow = { item: FleetItem; lines: FleetLine[]; topology?: FleetTopology; disk_target?: number } | { inaccessible: true };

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
  /** True when the value that stands for several objects is the worst of them, not their sum (a measure that does not add up). */
  worst?: boolean;
  /** The racks of a block of the form topology, in the order of the drawing. */
  racks?: DashboardRack[];
  /** The objects folded in « others » (treemap). */
  others?: { count: number; value: number };
  cluster?: DashboardClusterValue;
  /** The flow of the topics of a block of the form flow (the objects stay empty); absent when the block names no topic. */
  flow?: Flow;
  /** The grid of a block of the form heat or peaks. */
  heat?: DashboardHeat;
  /** The clusters of a block of the form cluster_state. */
  clusters?: DashboardClusterRow[];
  /** The form thread. */
  thread?: DashboardThread;
  /** The form events. */
  events?: DashboardEvents;
  /** The form saturation. */
  saturation?: DashboardSaturation;
  /** The option `usual` of a curve: `lo` and `hi` aligned on the points, null for an hour without a band. */
  usual?: DashboardUsual;
  /** True when no hour has a band yet. */
  usual_missing?: boolean;
  /** The form partitions. */
  partitions?: DashboardPartitions;
  /** The form matrix. */
  matrix?: DashboardMatrix;
  /** The form calendar. */
  calendar?: DashboardCalendar;
  quadrant?: DashboardQuadrant;
  ranking?: DashboardRanking;
  beforeafter?: DashboardBeforeAfter;
  waterfall?: DashboardWaterfall;
  deviation?: DashboardDeviation;
  balance?: DashboardBalance;
  horizon?: DashboardHorizon;
  cumulative?: DashboardCumulative;
  candles?: DashboardCandles;
  parallel?: DashboardParallel;
  marimekko?: DashboardMarimekko;
}

/** The form quadrant: `x`, `y`, `size` are names of measures (size empty when none); `hot` marks a point in trouble. */
export interface DashboardQuadrant {
  x: string;
  y: string;
  size: string;
  x_unit: string;
  y_unit: string;
  size_unit: string;
  log_x: boolean;
  log_y: boolean;
  median_x: number | null;
  median_y: number | null;
  points: { name: string; x: number | null; y: number | null; size: number | null; hot: boolean }[];
}

/** The form ranking: per object, its rank and its value at each step (null: no measure). `from` and `step` in seconds. */
export interface DashboardRanking {
  from: number;
  step: number;
  unit: string;
  rows: { name: string; ranks: (number | null)[]; values: (number | null)[] }[];
}

/** The form beforeafter: two periods `[from, to]` (Unix seconds); `change` is a ratio (0.25 = +25 %), null for a new object. */
export interface DashboardBeforeAfter {
  unit: string;
  before: [number, number];
  after: [number, number];
  rows: { name: string; before: number | null; after: number | null; change: number | null }[];
  /** Moved by less than 25 %. */
  others: number;
  /** No reading in the last hour: nothing is said of them. */
  unread?: number;
}

/** The form waterfall: from `start` to `end` by the steps of the children of `parent`. */
export interface DashboardWaterfall {
  parent: string;
  /** The object of the steps (topic, broker or group): a step leads to its page. */
  child: DashboardBlock['object'];
  unit: string;
  start: number | null;
  end: number | null;
  steps: { name: string; delta: number }[];
  others: number;
  others_delta: number;
  /** What the disks of a cluster gained or lost that no topic explains: a last step of its own. */
  rest?: number;
}

/** The form deviation: per cell, its value, the band of the usual `lo`..`hi` and its state `s`. `from` and `step` in seconds. */
export interface DashboardDeviation {
  from: number;
  step: number;
  unit: string;
  rows: { name: string; cells: { v: number | null; lo: number | null; hi: number | null; s: 'in' | 'above' | 'below' | 'none' }[] }[];
}

/** The form balance: the brokers by rack around the `mean`; `band` is a fraction (0.2), `off` a ratio to the mean. */
export interface DashboardBalance {
  unit: string;
  mean: number | null;
  band: number;
  racks: { name: string; brokers: { id: number; value: number | null; up: boolean; off: number | null; out?: 'over' | 'under'; empty?: boolean }[] }[];
}

/** The form horizon: one row of values per object, `max` the scale of the bands. `from` and `step` in seconds. */
export interface DashboardHorizon {
  from: number;
  step: number;
  unit: string;
  max: number;
  rows: { name: string; values: (number | null)[] }[];
}

/** The form cumulative: what a group had to read since `from` and what it read (the gap is the lag, `read` may be negative).
 * `from` and `step` in seconds, and every time is in Unix seconds. */
export interface DashboardCumulative {
  from: number;
  step: number;
  state: 'ok' | 'empty' | 'share';
  topics: string[];
  written: (number | null)[];
  read: (number | null)[];
  /** The greatest lag, present as soon as there is a point; `behind` (seconds, worst partition) is null when not measured.
   * `own` (seconds): since when the writes had reached what is read at `t`; null when that is before the window. */
  worst?: { t: number; lag: number; behind: number | null; own: number | null };
  /** The speeds between two points; absent when there is none. */
  rates?: { from: number; to: number; written: number; read: number };
  /** `topic` is empty for `stopped`. */
  marks: { t: number; to: number; kind: 'stopped' | 'back' | 'recreated'; topic: string }[];
}

/** The form candles: one candle per step of `step` seconds from `from` (unix s), null where there is no point. */
export interface DashboardCandles {
  from: number;
  step: number;
  unit: string;
  /** The direction that is bad; empty when neither is. */
  worse: '' | 'up' | 'down';
  /** What a point of 5 minutes is worth: its peak, its mean (a measure of an agent, or the commits of a group, beyond 72h), or (empty) the measure itself. */
  points: '' | 'peak' | 'mean';
  cells: ({ o: number; c: number; lo: number; hi: number } | null)[];
}

/** The form parallel: one value per axis for each object; `leads` are the axes (from 0) where it alone is first. */
export interface DashboardParallel {
  axes: { measure: string; unit: string; max: number }[];
  /** `empty`: a broker with no replica. */
  rows: { name: string; rack: string; empty: boolean; values: (number | null)[]; leads: number[] }[];
}

/** The form marimekko: the size of the topics (biggest first) over the parts, brokers or racks; `cells` are aligned on `parts`. */
export interface DashboardMarimekko {
  by: 'broker' | 'rack';
  unit: string;
  /** `empty`: no replica. */
  parts: { name: string; rack: string; empty: boolean }[];
  /** `gap`: at least one size is missing (`bytes` then sums the known ones), or the sizes are kept from before a silent broker or a failed log directory. */
  topics: { name: string; bytes: number; gap: '' | 'missing' | 'kept'; cells: { bytes: number; hot: boolean }[] }[];
}

/** The band of the usual of a curve. */
export interface DashboardUsual {
  lo: (number | null)[];
  hi: (number | null)[];
  /** Per point: -1 under the band, 0 inside, 1 above (the server compares, with its tolerance). */
  out: (-1 | 0 | 1)[];
  /** The hour furthest from the band (`t` starts the hour, Unix seconds; `bound` 0: say the gap in value); null when none. */
  worst: { t: number; value: number; bound: number } | null;
}

/** The form matrix: indices into `groups` and `topics`; `lag` 0 is read without lag, `lost` says messages went unread. */
export interface DashboardMatrix {
  groups: { name: string; state: string }[];
  topics: string[];
  /** `delay` (seconds) is absent when the measure of the block is empty. */
  pairs: { g: number; t: number; lag: number; lost: boolean; delay?: number | null }[];
  /** The measure of the block: empty (the lag) or `group_topic_delay`. */
  measure?: string;
  more_groups: number;
  more_topics: number;
}

/** The form calendar: one row of 24 hours per day (null: no measure). */
export interface DashboardCalendar {
  /** See `DashboardObject.mean_size`. */
  mean_size?: number;
  from: number;
  days: string[];
  hours: (number | null)[][];
  unit: string;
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

/** The catalogue of the server (GET …/dashboard/catalogue): what a block can be made of. */
export interface DashboardCatalogue {
  objects: { name: string; count: number; names?: string[] }[];
  measures: { name: string; object: string; unit: string; family: string; series: boolean; agent: '' | 'broker' | 'host'; available: boolean; usual: boolean }[];
  forms: { name: string; group: 'now' | 'time' | 'compare' | 'structure'; min: DashboardSize; default: DashboardSize; max: DashboardSize; min_objects: number; max_objects: number; sum: boolean; objects: string[]; windows: string[] }[];
  windows: string[];
  max_window: string;
  reduces: string[];
  selections: string[];
  limits: { blocks: number; rows: number; selection: number };
}

/** The verdict of the server on one form for a draft: `ok`, or the code of the refusal with its bounds (`min`, `max`) and the count `n` it found. */
export interface DraftVerdict {
  form: string;
  ok: boolean;
  code?: string;
  min?: number;
  max?: number;
  n?: number;
  /** True when the form is admitted only without a measure: the preview and the save drop the measure. */
  bare?: boolean;
  /** Code `window`: the windows the form takes for the measure of the draft. */
  windows?: string[];
  /** The reductions under which the form is admitted; `ok` means the list is not empty. */
  reduces: string[];
}

/** POST …/dashboard/draft: nothing is saved. `block`, `cells`, `shortened` and `data` are absent when the form of the draft is refused (`error` says why). */
export interface DashboardDraft {
  verdicts: DraftVerdict[];
  block?: DashboardBlock;
  cells?: { id: string; col: number; row: number; w: number; h: number }[];
  shortened?: string[];
  data?: DashboardBlockData;
  error?: { code: string; message: string };
  /** The number of objects the selection resolves. */
  count?: number;
  /** Set when the place cannot be made: the board is full (`blocks`) or out of rows (`rows`). */
  refuse?: 'blocks' | 'rows';
}

/** The base of the routes: the board of a cluster, or the global one when `cluster` is absent. */
export const dashboardBase = (cluster?: string) => (cluster ? `/clusters/${enc(cluster)}/dashboard` : '/dashboard');

export const dashboardApi = {
  dashboard: (cluster?: string, s?: AbortSignal) => get<DashboardView>(dashboardBase(cluster), {}, s),
  /** Adds the block or replaces the one with this id. */
  dashboardPutBlock: (b: DashboardBlock, cluster?: string) => put<DashboardView>(`${dashboardBase(cluster)}/blocks/${enc(b.id)}`, b),
  dashboardRemoveBlock: (id: string, cluster?: string) => send<DashboardView>('DELETE', `${dashboardBase(cluster)}/blocks/${enc(id)}`),
  /** Puts the block at the cell (col, row); the blocks it covers are pushed down. */
  dashboardMoveBlockTo: (id: string, col: number, row: number, cluster?: string) => post<DashboardView>(`${dashboardBase(cluster)}/blocks/${enc(id)}/move`, { col, row }),
  dashboardResizeBlock: (id: string, w: number, h: number, cluster?: string) => post<DashboardView>(`${dashboardBase(cluster)}/blocks/${enc(id)}/resize`, { w, h }),
  /** Undoes the last batch; a 409 with the code NOTHING_TO_UNDO when none is left. */
  dashboardUndo: (cluster?: string) => post<DashboardView>(`${dashboardBase(cluster)}/undo`),
  dashboardBlockData: (id: string, cluster?: string, s?: AbortSignal) => get<DashboardBlockData>(`${dashboardBase(cluster)}/blocks/${enc(id)}/data`, {}, s),
  /** The scopes where the caller has a dashboard: a cluster id, "" for the global one. */
};

/** The catalogue at `base` (dashboardBase(cluster), or '/dashboard'); on the global board `cluster` names the cluster asked. */
export const getDashboardCatalogue = (base: string, cluster?: string, s?: AbortSignal) => get<DashboardCatalogue>(`${base}/catalogue`, cluster ? { cluster } : {}, s);

/** The verdicts, the place and the preview of a block being composed; the board is not touched. */
export const postDashboardDraft = (base: string, block: DashboardBlock) => post<DashboardDraft>(`${base}/draft`, block);
