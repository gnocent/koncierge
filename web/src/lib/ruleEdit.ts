// The editor of the rules (section Rules of the screen Alerts): a rule as `alerts.rules` writes it (`RuleSpec`) to the
// fields of the form and back, without losing anything the form does not say; its checks, which follow those of the
// server (internal/rules, `Compile`); the sentence that tells the rule in words; the starts that the screens offer
// (a group, a curve, four models); and the text of what will be written. Types and pure functions only, so that
// the tests of Playwright read it as it is.
import type { ClusterRule, RuleCatalog, RuleSpec } from './api';

/** How many conditions a rule may add to its main one (three in all), as the server (`rules.MaxAnd`). */
export const MAX_AND = 2;

/** The durations the form offers as blocks (the empty one is "at once"); any other one is "other" and is kept as written. */
export const FOR_BLOCKS = ['', '1m', '5m', '10m', '15m', '30m', '1h'] as const;
export const SEVERITIES = ['info', 'warn', 'severe'] as const;
export const OPERATORS = ['<', '<=', '>', '>='] as const;
/** What a relative rule compares with: an hour or a day earlier, or (a metric of brokers) the other brokers of the rack. */
export const COMPARES = ['', '1h', '1d', 'peers'] as const;

/**
 * The units in which a threshold is written, by the unit of the metric: a duration in seconds as s, min or h; a size as octets, Kio, Mio, Gio (the
 * 1,024 steps that the screens use). The rule keeps the figure in the unit of the metric: only the typing changes.
 */
export interface Scale {
  /** The key of the block, stable (`s`, `min`, `h`, `B`, `KiB`...). */
  key: string;
  /** How many units of the metric make one of this. */
  factor: number;
}

const BYTE_SCALES = ['B', 'KiB', 'MiB', 'GiB'].map((key, i) => ({ key, factor: 1024 ** i }));

/** The scales of a unit, or null when its figure is written as it is. */
export function scalesOf(unit: string): Scale[] | null {
  switch (unit) {
    case 'seconds':
      return [{ key: 's', factor: 1 }, { key: 'min', factor: 60 }, { key: 'h', factor: 3600 }];
    case 'bytes':
    case 'bytes/s':
      return BYTE_SCALES;
    default:
      return null;
  }
}

/** The largest scale in which the value is a whole number of steps (300 s is 5 min); the first one for what is not a figure, or is nothing. */
export function bestScale(scales: Scale[], value: string): Scale {
  const n = Number(value);
  if (value.trim() === '' || !Number.isFinite(n) || n === 0) return scales[0];
  return [...scales].reverse().find((s) => Number.isInteger(n / s.factor) && Math.abs(n) >= s.factor) ?? scales[0];
}

/** A figure as typed, the decimal comma accepted; NaN when it is not one. */
const typed = (text: string): number => Number(text.trim().replace(',', '.'));
const clean = (n: number): string => String(Number(n.toPrecision(12)));

/** The value of the rule as it is typed in a scale: 300 is 5 in min. What is not a figure stays as it is. */
export function scaledText(value: string, factor: number): string {
  const n = Number(value);
  return value.trim() === '' || !Number.isFinite(n) ? value : clean(n / factor);
}

/** What is typed in a scale as the value of the rule: 5 in min is 300. What is not a figure stays as it is, for the checks to say so. */
export function unscaledText(text: string, factor: number): string {
  const n = typed(text);
  return text.trim() === '' || !Number.isFinite(n) ? text : clean(n * factor);
}

/** The keys of a rule that the form has fields for; every other key of a rule is kept as it is (`extra`). */
const KNOWN = ['name', 'metric', 'vs', 'op', 'value', 'floor', 'for', 'severity', 'clusters', 'brokers', 'match', 'except', 'off_in', 'and'];

/** A condition added to the main one, as typed: its metric, comparison and value (the value alone, never `vs` or `floor`). */
export interface AndForm {
  metric: string;
  op: string;
  value: string;
}

/** The fields of the form. Everything is text or a list of values, as the person typed it; `extra` is what the form does not know. */
export interface RuleForm {
  name: string;
  metric: string;
  op: string;
  value: string;
  vs: string;
  floor: string;
  /** The duration as written: `10m`, `90m`, `1h30m`; empty for at once. */
  forText: string;
  severity: string;
  /** Empty for all the clusters. */
  clusters: string[];
  brokers: number[];
  match: string;
  except: string;
  offIn: string[];
  /** The conditions added to the main one (`MAX_AND` at most), all of which must hold at once on the same object. */
  and: AndForm[];
  /** The keys of the rule that the form does not know, in their order: kept and written back as they are. */
  extra: Record<string, unknown>;
}

export const emptyForm = (): RuleForm => ({
  name: '', metric: '', op: '>', value: '', vs: '', floor: '', forText: '', severity: '', clusters: [], brokers: [], match: '', except: '', offIn: [], and: [], extra: {},
});

const asText = (v: unknown): string => (v === undefined || v === null ? '' : String(v));

/** The rule as the form shows it: every key the form knows in its field, the others in `extra`. */
export function ruleToForm(r: RuleSpec): RuleForm {
  const extra: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(r)) if (!KNOWN.includes(k)) extra[k] = v;
  return {
    name: asText(r.name),
    metric: asText(r.metric),
    op: asText(r.op) || '>',
    value: asText(r.value),
    vs: asText(r.vs),
    floor: asText(r.floor),
    forText: asText(r.for),
    severity: asText(r.severity),
    clusters: [...(r.clusters ?? [])],
    brokers: [...(r.brokers ?? [])],
    match: asText(r.match),
    except: asText(r.except),
    offIn: [...(r.off_in ?? [])],
    and: Array.isArray(r.and) ? (r.and as Record<string, unknown>[]).map((c) => ({ metric: asText(c.metric), op: asText(c.op) || '>', value: asText(c.value) })) : [],
    extra,
  };
}

/** The form as a rule: the keys in the order of the reference, the unknown ones after, and nothing for a field left empty. */
export function formToRule(f: RuleForm): RuleSpec {
  const out: Record<string, unknown> = { name: f.name, metric: f.metric };
  if (f.vs) out.vs = f.vs;
  out.op = f.op;
  out.value = f.value.trim() === '' || Number.isNaN(typed(f.value)) ? f.value : typed(f.value);
  if (f.floor.trim() !== '') out.floor = Number.isNaN(typed(f.floor)) ? f.floor : typed(f.floor);
  if (f.forText) out.for = f.forText;
  if (f.severity) out.severity = f.severity;
  if (f.clusters.length) out.clusters = [...f.clusters];
  if (f.brokers.length) out.brokers = [...f.brokers];
  if (f.match) out.match = f.match;
  if (f.except) out.except = f.except;
  if (f.offIn.length) out.off_in = [...f.offIn];
  if (f.and.length) out.and = f.and.map((c) => ({ metric: c.metric, op: c.op, value: c.value.trim() === '' || Number.isNaN(typed(c.value)) ? c.value : typed(c.value) }));
  for (const [k, v] of Object.entries(f.extra)) out[k] = v;
  return out as RuleSpec;
}

/** A duration in ms as the file writes it: whole hours, else whole minutes, else seconds; undefined for none. */
export function durationText(ms: number): string | undefined {
  if (!ms || ms <= 0) return undefined;
  if (ms % 3_600_000 === 0) return `${ms / 3_600_000}h`;
  if (ms % 60_000 === 0) return `${ms / 60_000}m`;
  return `${Math.round(ms / 1000)}s`;
}

/** A duration as the file writes it (`90m`, `1h30m`, `45s`) in ms; undefined when it is not one. */
export function parseDuration(text: string): number | undefined {
  const m = /^(?:(\d+(?:\.\d+)?)h)?(?:(\d+(?:\.\d+)?)m)?(?:(\d+(?:\.\d+)?)s)?$/.exec(text.trim());
  if (!m || text.trim() === '') return undefined;
  return Math.round((Number(m[1] ?? 0) * 3600 + Number(m[2] ?? 0) * 60 + Number(m[3] ?? 0)) * 1000);
}

/** The rule that GET .../rules gives, as the file writes it: what the screen starts the editor from when it has not read the section. */
export function specOfApi(r: ClusterRule): RuleSpec {
  const s: Record<string, unknown> = { name: r.name, metric: r.metric };
  if (r.vs) s.vs = r.vs;
  s.op = r.op;
  s.value = r.value;
  if (r.vs && r.floor) s.floor = r.floor;
  const d = durationText(r.for);
  if (d) s.for = d;
  if (r.severity) s.severity = r.severity;
  if (r.clusters?.length) s.clusters = [...r.clusters];
  if (r.brokers?.length) s.brokers = [...r.brokers];
  if (r.match) s.match = r.match;
  if (r.except) s.except = r.except;
  if (r.off_in?.length) s.off_in = [...r.off_in];
  if (r.and?.length) s.and = r.and.map((c) => ({ metric: c.metric, op: c.op, value: c.value }));
  return s as RuleSpec;
}

/** Which block a duration is: its own text when the form offers it, else `other`. */
export const forBlock = (f: RuleForm): string => ((FOR_BLOCKS as readonly string[]).includes(f.forText) ? f.forText : 'other');

/** What is wrong with a field: its key in the rule and a stable code, the same as the server's (`field` and `field_code`). */
export interface FieldProblem {
  field: string;
  code: string;
}

const NAME = /^[a-z0-9-]+$/;

/** Which objects a metric is about, as the server says it (`rules.Space`): a metric of the machine may name a mount point or a disk instead. Empty for an unknown metric. */
export function spaceOf(metric: string, catalog: RuleCatalog | undefined): string {
  if (metric === 'host.fs_used_ratio') return 'mount';
  if (metric === 'host.disk_read_bytes' || metric === 'host.disk_written_bytes') return 'disk';
  return catalog?.metrics.find((x) => x.name === metric)?.scope ?? '';
}

const sense = (op: string): string => (op.startsWith('>') ? 'above' : 'below');

/** The codes of the conditions added, in the order of the server's checks (it says the first; the form says each one once). */
function checkAnd(f: RuleForm, catalog: RuleCatalog | undefined): string[] {
  const codes: string[] = [];
  const add = (c: string) => codes.includes(c) || codes.push(c);
  if (f.and.length > MAX_AND) add('and_too_many');
  const seen = [{ metric: f.metric, sense: sense(f.op) }];
  const mainSpace = spaceOf(f.metric, catalog);
  for (const c of f.and) {
    if (catalog && !catalog.metrics.some((x) => x.name === c.metric)) add('and_unknown_metric');
    else if (!c.metric.includes('.')) add('and_unknown_metric');
    if (!(OPERATORS as readonly string[]).includes(c.op)) add('and_bad_op');
    if (c.value.trim() === '' || Number.isNaN(typed(c.value))) add('and_value_required');
    if (catalog && mainSpace && spaceOf(c.metric, catalog) && spaceOf(c.metric, catalog) !== mainSpace) add('and_other_objects');
    if (seen.some((o) => o.metric === c.metric && o.sense === sense(c.op))) add('and_same_condition');
    seen.push({ metric: c.metric, sense: sense(c.op) });
  }
  return codes;
}

/** The checks of the server, on the form, so that most refusals come before the save. `others` are the names of the other rules. */
export function checkRule(f: RuleForm, catalog: RuleCatalog | undefined, others: string[]): FieldProblem[] {
  const out: FieldProblem[] = [];
  const bad = (field: string, code: string) => out.push({ field, code });
  if (!NAME.test(f.name)) bad('name', 'bad_name');
  else if (others.includes(f.name)) bad('name', 'duplicate_name');
  const m = catalog?.metrics.find((x) => x.name === f.metric);
  if (!f.metric.includes('.')) bad('metric', 'bad_metric');
  else if (catalog && !m) bad('metric', 'unknown_metric');
  if (!(OPERATORS as readonly string[]).includes(f.op)) bad('op', f.op === '' ? 'op_required' : 'bad_op');
  if (f.value.trim() === '' || Number.isNaN(typed(f.value))) bad('value', 'value_required');
  if (f.forText && parseDuration(f.forText) === undefined) bad('for', 'bad_duration');
  if (f.vs && !(COMPARES as readonly string[]).includes(f.vs)) bad('vs', 'bad_vs');
  else if (f.vs === 'peers' && m && !m.peers) bad('vs', 'peers_scope');
  else if (f.vs && m && !m.relative) bad('vs', 'vs_without_series');
  if (!f.vs && f.floor.trim() !== '') bad('floor', 'floor_needs_vs');
  if (f.floor.trim() !== '' && typed(f.floor) < 0) bad('floor', 'negative_floor');
  if (f.severity && !(SEVERITIES as readonly string[]).includes(f.severity)) bad('severity', 'bad_severity');
  if (f.brokers.some((id) => id < 0)) bad('brokers', 'negative_broker');
  if (f.brokers.length && m && m.scope !== 'broker' && m.scope !== 'host') bad('brokers', 'brokers_scope');
  for (const key of ['match', 'except'] as const) {
    if (!f[key]) continue;
    if (m?.scope === 'broker') bad(key, 'match_for_broker');
    else {
      try {
        new RegExp(f[key]);
      } catch {
        bad(key, 'bad_pattern');
      }
    }
  }
  for (const code of checkAnd(f, catalog)) bad('and', code);
  const envs = catalog?.environments;
  f.offIn.forEach((e, i) => {
    if (envs && !envs.includes(e)) bad('off_in', 'unknown_environment');
    else if (f.offIn.indexOf(e) !== i) bad('off_in', 'duplicate_environment');
  });
  return out;
}

/** The terms of the rule for its sentence (`ruleSentence` of rules.ts): the unit comes from the catalog. */
export function termsOf(f: RuleForm, catalog: RuleCatalog | undefined): { metric: string; op: ClusterRule['op']; value: number; unit: string; for: number; vs?: ClusterRule['vs']; floor?: number; and?: ClusterRule['and'] } {
  const unit = catalog?.metrics.find((x) => x.name === f.metric)?.unit ?? '';
  return {
    metric: f.metric,
    op: (OPERATORS as readonly string[]).includes(f.op) ? (f.op as ClusterRule['op']) : '>',
    value: typed(f.value) || 0,
    unit,
    for: parseDuration(f.forText) ?? 0,
    vs: f.vs === '1h' || f.vs === '1d' || f.vs === 'peers' ? f.vs : undefined,
    floor: f.floor.trim() === '' ? undefined : typed(f.floor),
    and: f.and.length ? f.and.map((c) => ({ metric: c.metric, op: (OPERATORS as readonly string[]).includes(c.op) ? (c.op as ClusterRule['op']) : '>', value: typed(c.value) || 0, unit: catalog?.metrics.find((x) => x.name === c.metric)?.unit ?? '' })) : undefined,
  };
}

// The starts. Each gives a form to complete, never a saved rule.

/** The threshold that "Create a rule from this delay" proposes: one and a half times the highest delay of the last 24 hours, rounded up to 5 minutes (at least 5 minutes). */
export const thresholdFromDelay = (maxSeconds?: number): number => (maxSeconds && maxSeconds > 0 ? Math.max(300, Math.ceil((maxSeconds * 1.5) / 300) * 300) : 300);

/** "Create a rule from this delay": the highest delay in seconds of the group over the last 24 hours (`lagSeconds`), as `thresholdFromDelay` has it. */
export function startFromGroup(group: string, lagSeconds?: number): RuleForm {
  const round = thresholdFromDelay(lagSeconds);
  return {
    ...emptyForm(),
    name: `retard-${group.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')}`.slice(0, 60),
    metric: 'group.lag_seconds',
    op: '>',
    value: String(round),
    forText: '10m',
    severity: 'warn',
    match: `^${group.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`,
  };
}

/** "Alert here" on a curve: the metric of the curve, its object and the value pointed at. */
export function startFromCurve(metric: string, object: string, value: number | undefined, scope: 'broker' | 'host' | 'group' | 'topic'): RuleForm {
  const f: RuleForm = { ...emptyForm(), metric, op: '>', value: value === undefined ? '' : String(value), forText: '10m', severity: 'warn' };
  if (scope === 'broker') {
    const id = Number(object);
    if (Number.isInteger(id) && id >= 0) f.brokers = [id];
  } else if (object) {
    f.match = `^${object.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`;
  }
  f.name = `${metric.split('.')[1] ?? 'regle'}-${(object || 'tous').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')}`.replace(/_/g, '-').slice(0, 60);
  return f;
}

/** The four models of the editor: this delay, a drop of production, a peak of traffic, the disk of a machine. */
export const MODELS = ['lag', 'drop', 'peak', 'disk'] as const;
export type Model = (typeof MODELS)[number];

export function startFromModel(model: Model): RuleForm {
  const base = emptyForm();
  switch (model) {
    case 'lag':
      return { ...base, name: 'retard-groupe', metric: 'group.lag_seconds', op: '>', value: '300', forText: '10m', severity: 'warn' };
    case 'drop':
      return { ...base, name: 'chute-production', metric: 'topic.produced', vs: '1d', op: '<', value: '-50', floor: '10', forText: '10m', severity: 'warn' };
    case 'peak':
      return { ...base, name: 'pic-de-trafic', metric: 'topic.produced', vs: '1h', op: '>', value: '100', floor: '10', forText: '5m', severity: 'info' };
    case 'disk':
      return { ...base, name: 'disque-machine', metric: 'host.fs_used_ratio', op: '>', value: '0.85', forText: '15m', severity: 'warn' };
  }
}

/** What will be written in `alerts.rules`, as the YAML of the file shows one rule: for "See what will be written" and "Copy the rule". */
export function writtenText(r: Record<string, unknown>): string {
  const scalar = (v: unknown): string => {
    if (typeof v === 'string') return /^[A-Za-z0-9_.-]+$/.test(v) && !/^(true|false|null|yes|no|on|off|~)$/i.test(v) && Number.isNaN(Number(v)) ? v : JSON.stringify(v);
    if (Array.isArray(v)) return `[${v.map(scalar).join(', ')}]`;
    if (v !== null && typeof v === 'object') return JSON.stringify(v);
    return String(v);
  };
  const keys = Object.keys(r).filter((k) => r[k] !== undefined);
  return keys.map((k, i) => `${i === 0 ? '- ' : '  '}${k}: ${scalar(r[k])}`).join('\n');
}

/**
 * The start that the address of the editor asks for (`?view=rules&new=1&…`): a group (`group`, and its `lag` in seconds), a curve (`metric`, `object`, `value`,
 * `scope`), a model (`model`), or nothing. `from` says what it starts from, for the screen to put in words.
 */
export function startFromQuery(q: URLSearchParams): { form: RuleForm; from?: { kind: 'group'; name: string } | { kind: 'curve'; metric: string; object: string } } {
  const group = q.get('group');
  if (group) return { form: startFromGroup(group, Number(q.get('lag')) || undefined), from: { kind: 'group', name: group } };
  const metric = q.get('metric');
  const asked = q.get('value');
  const value = asked === null || asked === '' ? undefined : Number(asked);
  const scope = q.get('scope');
  if (metric && (value === undefined || Number.isFinite(value)) && (scope === 'broker' || scope === 'host' || scope === 'group' || scope === 'topic')) {
    const object = q.get('object') ?? '';
    return { form: startFromCurve(metric, object, value, scope), from: { kind: 'curve', metric, object } };
  }
  const model = q.get('model');
  if (model && (MODELS as readonly string[]).includes(model)) return { form: startFromModel(model as Model) };
  return { form: emptyForm() };
}
