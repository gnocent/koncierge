// The writing of the rules and of the shipped problems: both live in the section `alerts` of the settings, which is read as a value (JSON),
// changed, and saved by value with the version it was read at and a comment. The answer is classified into what the screen says:
// in force, saved but not put in force, conflict, kept by the file, repair mode, refused (with the field and its code).
import { ApiError, type EventSpec, type RuleSpec } from './api';
import { num } from './format';
import { t, tk } from './i18n';
import { problemOf, settingsApi, type SectionText, type SettingsSection, type WriteResult } from './settings';

/** The section `alerts` as it was read: its value, the version it comes from (the lock of a save), where it is kept. */
export interface AlertsDoc {
  section: SettingsSection;
  base: number;
  value: Record<string, unknown>;
}

export interface ShippedEntry {
  name: string;
  off_in?: string[];
  /** A shipped threshold only: the threshold and the duration (`10m`) that differ from its definition. */
  value?: number;
  for?: string;
  [key: string]: unknown;
}

export async function readAlerts(): Promise<AlertsDoc> {
  const got = await settingsApi.section('alerts');
  return docOf(got);
}

export const docOf = (got: SectionText): AlertsDoc => ({ section: got.section, base: got.base_version, value: (got.value ?? {}) as Record<string, unknown> });

/** The rules of the section, as written (every key kept). */
export const rulesOf = (doc: AlertsDoc): RuleSpec[] => (Array.isArray(doc.value.rules) ? (doc.value.rules as RuleSpec[]) : []);

/** The rules on events of the section, as written (every key kept). */
export const eventsOf = (doc: AlertsDoc): EventSpec[] => (Array.isArray(doc.value.events) ? (doc.value.events as EventSpec[]) : []);

/** The entries of `alerts.shipped`. */
export const shippedOf = (doc: AlertsDoc): ShippedEntry[] => (Array.isArray(doc.value.shipped) ? (doc.value.shipped as ShippedEntry[]) : []);

/** The section with its list `key` replaced; the other keys stay as they are. An empty list is dropped, as the file would not write it. */
export function withKey(doc: AlertsDoc, key: 'rules' | 'shipped' | 'events', list: unknown[]): Record<string, unknown> {
  const next = { ...structuredClone(doc.value) };
  if (list.length) next[key] = list;
  else delete next[key];
  return next;
}

/** `alerts.shipped` with the entry of a problem set to `offIn`, or taken out (the default is back) when `offIn` is null. */
export function shippedWith(doc: AlertsDoc, name: string, offIn: string[] | null): ShippedEntry[] {
  const rest = shippedOf(doc).filter((e) => e.name !== name);
  return offIn === null ? rest : [...rest, { name, off_in: offIn }];
}

/**
 * `alerts.shipped` with the entry of a shipped threshold set to what differs from its definition: `value`, `for` and `off_in`, each only when it is
 * not the default; no entry at all when nothing differs. A key of the entry that the screen does not know is kept.
 */
export function thresholdWith(doc: AlertsDoc, name: string, set: { value?: number; for?: string; off_in?: string[] }): ShippedEntry[] {
  const old = shippedOf(doc).find((e) => e.name === name);
  const rest = shippedOf(doc).filter((e) => e.name !== name);
  const entry: ShippedEntry = { name };
  if (set.value !== undefined) entry.value = set.value;
  if (set.for !== undefined) entry.for = set.for;
  if (set.off_in !== undefined) entry.off_in = set.off_in;
  for (const [k, v] of Object.entries(old ?? {})) if (!['name', 'value', 'for', 'off_in'].includes(k)) entry[k] = v;
  return Object.keys(entry).length === 1 ? rest : [...rest, entry];
}

/** What went wrong, in clear words, by the code of the answer (never the text of the server, which is English): for a failure that has no field. */
export function failureWords(e: unknown): string {
  if (!(e instanceof ApiError)) return t('rules.fail.network');
  const code = typeof e.body?.code === 'string' ? e.body.code : e.code;
  return tk(`rules.fail.${code}`, {}, t(e.status === 403 ? 'rules.fail.forbidden' : e.status === 404 ? 'rules.fail.not_found' : e.status === 429 ? 'rules.fail.busy' : e.status === 502 || e.status === 503 ? 'rules.fail.unavailable' : 'rules.fail.other'));
}

/** What a write came to. */
export type Outcome =
  /** In force at once (`hot`), or written for the next start; `unchanged`: the same as before. */
  | { kind: 'saved'; version?: number; hot: boolean; unchanged: boolean }
  /** Written, and the application at once failed: the version before stays in force. */
  | { kind: 'not_applied'; version?: number }
  | { kind: 'conflict'; current?: number; by?: string; ts?: number }
  | { kind: 'file' }
  | { kind: 'repair' }
  | { kind: 'forbidden' }
  /** The server refused the document: the field of the rule at fault, when it says it. */
  | { kind: 'refused'; field?: string; code?: string; why: string }
  | { kind: 'error'; why: string };

function classifyResult(r: WriteResult): Outcome {
  if (r.applies === 'failed') return { kind: 'not_applied', version: r.version?.id };
  return { kind: 'saved', version: r.version?.id, hot: r.applies === 'hot', unchanged: r.status === 'unchanged' };
}

function classifyError(e: unknown): Outcome {
  const p = problemOf(e);
  if (p) {
    switch (p.code) {
      case 'version_conflict':
        return { kind: 'conflict', current: p.current, by: p.by, ts: p.ts };
      case 'kept_in_file':
      case 'secret_inline':
        return { kind: 'file' };
      case 'repair_mode':
      case 'from_yaml':
        return { kind: 'repair' };
      case 'invalid_settings':
        return { kind: 'refused', field: p.field, code: p.field_code, why: p.error };
      default:
        return { kind: 'error', why: failureWords(e) };
    }
  }
  if (e instanceof ApiError && (e.status === 403 || e.status === 404)) return { kind: 'forbidden' };
  return { kind: 'error', why: failureWords(e) };
}

/** Saves a section of the settings with `value`, from the version `doc` was read at. Never throws: the outcome says. */
export async function writeSection(key: string, doc: { section: SettingsSection; base: number }, value: unknown, comment: string): Promise<Outcome> {
  if (doc.section.read_only) return { kind: 'file' };
  try {
    return classifyResult(await settingsApi.save(key, { base_version: doc.base, comment, value }));
  } catch (e) {
    return classifyError(e);
  }
}

/** The same for the section `alerts`. */
export const writeAlerts = (doc: AlertsDoc, next: Record<string, unknown>, comment: string): Promise<Outcome> => writeSection('alerts', doc, next, comment);

/** What the server found wrong, in clear words: by the code of the field, never the raw text. */
export function fieldMessage(field: string | undefined, code: string | undefined): string {
  return tk(`rules.err.${code ?? ''}`, {}, t('rules.err.other', { field: field ?? '' }));
}

/** An outcome that wrote a version: it says which. */
export const wroteVersion = (o: Outcome): number | undefined => (o.kind === 'saved' || o.kind === 'not_applied' ? o.version : undefined);

/** A ratio of a shipped threshold (0.1) as the percent a person reads and types (10): without the float noise of 0.07 * 100. */
export const percentText = (ratio: number): string => String(Number((ratio * 100).toPrecision(12)));

/** The same, as a figure of a sentence (`7,5`). */
export const percentOf = (ratio: number): string => num(Number(percentText(ratio)));

/** A threshold counted in whole events (the returns of a broker in 24 h) is not a share: it is typed and said as a number. */
export const isCountUnit = (unit: string): boolean => unit === 'restarts';
/** A threshold in milliseconds (a write that lasts) is typed as a number too, and said with its unit. */
export const isMsUnit = (unit: string): boolean => unit === 'ms';
/** The value of a threshold as typed in its field. */
export const thrText = (unit: string, v: number): string => (isCountUnit(unit) || isMsUnit(unit) ? String(v) : percentText(v));
/** The figure of a title or a condition (`3`, `10 %`, `20 ms`). */
export const thrNum = (unit: string, v: number): string => (isCountUnit(unit) ? num(v) : isMsUnit(unit) ? `${num(v)} ms` : `${percentOf(v)} %`);
/** The figure of a sentence that stands alone (`3 redémarrages`, `10 %`, `20 ms`). */
export const thrFig = (unit: string, v: number): string => (isCountUnit(unit) ? t('rules.thr.restarts', { n: num(v) }) : thrNum(unit, v));
/** What was typed, as the value the server keeps (a ratio, a count or milliseconds); undefined when it is not a number. */
export const thrParse = (unit: string, text: string): number | undefined => {
  const n = Number(text.trim().replace(',', '.'));
  if (text.trim() === '' || !Number.isFinite(n)) return undefined;
  return isCountUnit(unit) || isMsUnit(unit) ? n : Number((n / 100).toPrecision(12));
};
/** A value the server would refuse: a share over 0 and up to 1, a whole count of at least 1, or a time over 0. */
export const thrWrong = (unit: string, v: number | undefined): boolean =>
  v === undefined || (isCountUnit(unit) ? !Number.isInteger(v) || v < 1 : isMsUnit(unit) ? v <= 0 : v <= 0 || v > 1);
