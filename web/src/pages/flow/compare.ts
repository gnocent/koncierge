// The comparison of the Flow screen with an older date (`vs`): which of its states holds, its sentence, the marks of the lines and of
// the ribbons, and what is gone. Pure: no Svelte, no DOM, no clock. The changes are those of the server (`compare`).
import type { FlowCompare } from '../../lib/api/flow';
import { dateTime, written } from '../../lib/format';
import { changeWords, goneName, goneOf, goneWords, nodeMarks, pairMarks, totalChanges, totalsWords, type Mark } from '../../lib/flowcompare';
import { t, tn } from '../../lib/i18n';
import { REST_GROUPS, REST_TOPICS, type FlowLines } from './model';

/** Why the comparison could not be read: the flow is then shown without it. `order`: the date is not before that of the flow; `nodata`: the history holds nothing yet of the newer side. */
export type Failure = 'order' | 'unread' | 'nodata';

/** Null for an error that is that of the flow itself, not of the comparison. */
export function failureOf(code: string): Failure | null {
  if (code === 'no_reading' || code === 'not_found') return null;
  return code === 'no_data' ? 'nodata' : code === 'bad_request' ? 'order' : 'unread';
}

export interface Compared {
  /** `failed`: could not be read, with « Retry »; `none`: nothing to compare with; `silent`: the collection is; `summary`: the changes. */
  state: 'failed' | 'silent' | 'none' | 'summary';
  text: string;
  /** The count of every change, when the lists are cut. */
  totals?: string;
  /** The rules of the comparison and the replay between the two dates go with a summary. */
  rules: boolean;
  /** Members, partitions and brokers carry no mark: said when they are not live. */
  hidden: boolean;
  /** The newer side, ms: where the replay ends. */
  recent: number;
}

interface Input {
  compare: FlowCompare | undefined;
  vs: number;
  failed: Failure | null;
  /** The date of the flow asked for, none when it is the present. */
  at: number | undefined;
  /** The date of the flow served. */
  flowAt: number;
  live: boolean;
}

/** Null while the comparison is being read. */
export function compared({ compare, vs, failed, at, flowAt, live }: Input): Compared | null {
  const recent = compare?.at ?? at ?? flowAt;
  const base = { rules: false, hidden: !failed && !live, recent };
  const older = dateTime(vs);
  if (failed === 'nodata') return { ...base, state: 'none', text: t('flow.compare.noneRecent', { vs: older }) };
  if (failed) return { ...base, state: 'failed', text: t(failed === 'order' ? 'flow.compare.failed.order' : 'flow.compare.failed') };
  if (!compare) return null;
  if (compare.none === 'collect_silent') return { ...base, state: 'silent', text: t('flow.compare.silent', { last: dateTime(compare.last_read ?? 0), vs: older }) };
  if (compare.none) {
    const text = compare.history_from ? t('flow.compare.none', { vs: older, from: dateTime(compare.history_from) }) : t('flow.compare.noneNoStart', { vs: older });
    return { ...base, state: 'none', text };
  }
  if (compare.truncated) return { ...base, rules: true, state: 'summary', text: t('flow.compare.truncated', { n: written(totalChanges(compare)) }), totals: totalsWords(compare) };
  const side = t(compare.last_read ? 'flow.compare.side.reading' : at === undefined ? 'flow.compare.side.slice' : 'flow.compare.side.date');
  return { ...base, rules: true, state: 'summary', text: `${t('flow.compare.summary', { vs: older, at: dateTime(recent), side, what: changeWords(compare) })} ${t('flow.compare.sides')}` };
}

export interface Marks {
  /** By the id of a line of either column. */
  lines: Map<string, Mark>;
  /** By `source|target`, the two lines a ribbon joins. */
  ribbons: Map<string, Mark>;
}

/** A ribbon that holds several changed readings, being folded, gives their number. */
export function marksOf(compare: FlowCompare | undefined, lines: FlowLines): Marks {
  const out: Marks = { lines: new Map(), ribbons: new Map() };
  if (!compare || compare.none) return out;
  const topics = new Set(lines.topics.map((l) => l.id));
  const groups = new Set(lines.groups.map((l) => l.id));
  for (const [id, mark] of nodeMarks(compare)) if (topics.has(id) || groups.has(id)) out.lines.set(id, mark);
  const found = new Map<string, Mark[]>();
  for (const [pair, mark] of pairMarks(compare)) {
    const [source, target] = pair.split('>');
    const key = `${topics.has(source) ? source : REST_TOPICS}|${groups.has(target) ? target : REST_GROUPS}`;
    found.set(key, [...(found.get(key) ?? []), mark]);
  }
  const joined = new Set(lines.links.map((l) => `${l.source}|${l.target}`));
  for (const [key, list] of found) {
    if (!joined.has(key)) continue;
    out.ribbons.set(key, list.length > 1 ? { kind: 'many', text: tn('flow.compare.pair', list.length) } : list[0]);
  }
  return out;
}

export interface Gone {
  id: string;
  name: string;
  words: string;
}

export const goneLines = (compare: FlowCompare | undefined): Gone[] => (!compare || compare.none ? [] : goneOf(compare).map((c) => ({ id: c.id, name: goneName(c), words: goneWords(c) })));
