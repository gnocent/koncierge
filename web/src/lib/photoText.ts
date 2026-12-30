// The text of an incident, to copy (figure 8 of the mock-up) and to open a mail with: what, since when, what stood close in time, where to
// look next. It says what coincides, never what caused what, and it never carries `issue.detail` (decision 6 of the plan). Pure: the hour is
// written by the `clock` it is given, so that a test fixes it.
import type { ChronicleBefore, ChronicleItem } from './api/chronicle';

/** The words: `t` of the screen. Injected so that this module imports nothing of the screen (a test runs it alone). */
export type Say = (key: string, vars?: Record<string, string | number>) => string;

export interface Clock {
  /** The hour of an instant, as a person reads it (09:14). */
  hour: (ms: number) => string;
  /** The date and hour of the reading (30/11/2026 09:14). */
  stamp: (ms: number) => string;
  /** The zone said after the stamp (UTC+1), with the offset it had at that instant: a date of summer is not said UTC+1. */
  zone: (ms: number) => string;
}

export interface IncidentText {
  /** The severity of the problem: severe, warn or info. */
  severity: string;
  cluster: string;
  /** The title the problem shows. */
  title: string;
  /** The facts it shows, one line each. */
  facts: string[];
  /** What the box « Que faire » says to check, already written, in its order. */
  checks: string[];
  /** The date of the reading (ms). */
  at: number;
  /** What stood close in time; absent when the reading failed or the problem is not dated. */
  before?: ChronicleBefore | null;
  /** The reading of the chronicle failed: the text says it does not know what coincides, instead of saying nothing. */
  beforeFailed?: boolean;
  /** The reading of « Où regarder ensuite » failed: the text says the checks are not known, as it does for the chronicle. */
  checksFailed?: boolean;
}

/** The elements that can coincide: a change or a gesture, not the alert itself nor a hole of the collection. */
const SOURCES: readonly string[] = ['event', 'gesture', 'operation', 'job', 'annotation'];

/** The element that stood closest before the date: on the object first, then next to it. Time and distance only. */
/** When an element began: an interval (`ts_lo` to `ts`) began at `ts_lo`; for one not ended `ts` is only the end of the window, never its date. */
const began = (i: ChronicleItem): number => (i.ts_lo && i.ts_lo > 0 ? i.ts_lo : i.ts);

export function coinciding(b: ChronicleBefore | null | undefined): ChronicleItem | null {
  if (!b) return null;
  for (const group of [b.self, b.near]) {
    const items = group.filter((i) => SOURCES.includes(i.source) && !i.covers);
    if (items.length) return items.reduce((a, c) => (began(c) > began(a) ? c : a));
  }
  return null;
}

const RELATIONS = ['leads', 'coordinates', 'hosted_by', 'read_by', 'reads'];

/** What an element is, in a few words: the label of its event, else its source. */
function what(i: ChronicleItem, t: Say): string {
  const key = `event.${i.type ?? ''}`;
  const label = i.source === 'event' && i.type ? t(key) : '';
  if (label && label !== key) return `${label} ${i.object.name}`.trim();
  const src = t(`photoText.source.${i.source}`);
  return i.object.name ? `${src} ${i.object.name}` : src;
}

/** The sentence of what coincides, or '' when nothing does. */
export function coincidesLine(b: ChronicleBefore | null | undefined, clock: Clock, t: Say): string {
  const i = coinciding(b);
  if (!i) return '';
  const rel = i.relation && RELATIONS.includes(i.relation) ? ` (${t(`photoText.rel.${i.relation}`)})` : '';
  // An element that goes on (an operation, a job) is said by its start; an interval is said from its start to its end.
  if (i.ongoing) return t('photoText.coincidesSince', { what: what(i, t), from: clock.hour(began(i)), rel });
  if (i.ts_lo && i.ts_lo > 0 && i.ts_lo !== i.ts) return t('photoText.coincidesBetween', { what: what(i, t), from: clock.hour(i.ts_lo), to: clock.hour(i.ts), rel });
  return t('photoText.coincides', { what: what(i, t), hour: clock.hour(i.ts), rel });
}

/** The text to copy: the title, the facts, what coincides, where to look next, the date of the reading. */
export function incidentText(i: IncidentText, clock: Clock, t: Say): string {
  const sev = t(`photoText.severity.${['severe', 'warn'].includes(i.severity) ? i.severity : 'info'}`);
  const out = [`[${sev}] ${i.cluster} : ${i.title}`, ...i.facts.filter((f) => f !== '')];
  const co = coincidesLine(i.before, clock, t);
  if (co) out.push(co);
  else if (i.beforeFailed) out.push(t('photoText.chronicleFailed'));
  if (i.checks.length) out.push(t('photoText.next'), ...i.checks.map((c, n) => `${n + 1}. ${c}`));
  else if (i.checksFailed) out.push(t('photoText.checksFailed'));
  out.push(t('photoText.reading', { when: clock.stamp(i.at), zone: clock.zone(i.at) }));
  return out.join('\n');
}
