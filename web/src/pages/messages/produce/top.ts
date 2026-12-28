// The verdict and the four figures of the writing of messages, and what each refusal of a preview says under its field. Pure: the words
// are given. A figure that is not known is a dash with its reason, never 0.
import type { TopicLog } from '../../../lib/api/messages';
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { ActionNote } from '../../../lib/api/actions.ts';
import { bytes, num, rate } from '../../../lib/format.ts';
import type { t, tn } from '../../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href'>;

/** By message, then by line of the form (`key`, `value`, `headers`, the path of a field, `''` for the whole message). */
export type Causes = Record<number, Record<string, string>>;

/** The values taken, when `expected` lists texts (`"EUR", "GBP"`); empty when it names a type. */
export function valuesOf(expected: string | undefined): string[] {
  try {
    const list: unknown = JSON.parse(`[${expected ?? ''}]`);
    return Array.isArray(list) && list.every((v) => typeof v === 'string') ? (list as string[]) : [];
  } catch {
    return [];
  }
}

/**
 * The blockers that name a message, under their lines; `rest` are those of the gesture itself. `lines`: the paths the form draws, null
 * when the value is a text. A field that has no line is said on the whole message, with its path.
 */
export function causesOf(blockers: ActionNote[], lines: string[] | null | ((i: number) => string[] | null), count: number, say: (n: ActionNote) => string, { t }: Words): { causes: Causes; rest: string[] } {
  const causes: Causes = {};
  const rest: string[] = [];
  const put = (i: number, line: string, text: string) => {
    const of = (causes[i] ??= {});
    of[line] = of[line] ? `${of[line]} · ${text}` : text;
  };
  for (const n of blockers) {
    const i = n.index ?? (count === 1 && n.part ? 0 : undefined);
    if (i === undefined) {
      rest.push(say(n));
      continue;
    }
    const drawn = typeof lines === 'function' ? lines(i) : lines;
    const whole = n.part === 'key' ? 'key' : drawn || !n.part ? '' : 'value';
    if (!n.fields?.length) {
      put(i, whole, say(n));
      continue;
    }
    for (const f of n.fields) {
      const expected = valuesOf(f.expected).join(', ') || f.expected;
      const text = f.code === 'missing' ? t('mprod.form.missing') : f.code === 'unknown' ? t('mprod.form.unknown') : expected ? t('mprod.form.value', { expected }) : t('mprod.form.valueBare');
      if (n.part !== 'key' && drawn?.includes(f.path)) put(i, f.path, text);
      else put(i, whole, f.path ? `${f.path} : ${text}` : text);
    }
  }
  return { causes, rest };
}

export type End = { kind: 'written'; written: number; refused: number; unknown: number; at: string } | { kind: 'sent' } | { kind: 'lost' };

export interface TopInput {
  /** `draft`: being typed; `preview`: checked on the cluster, nothing written. */
  step: 'draft' | 'preview' | 'send' | 'done';
  /** What Kafka answered, or that a request was made instead, or that no answer came. */
  end?: End;
  touched: boolean;
  /** The refusals of each message. */
  refusals: number[];
  schema: { subject: string; version: number } | null;
  /** The lines of the schema. */
  fields: number | null;
  /** The server has answered for what is shown. */
  checked: boolean;
  /** Why the registry does not say the schemas of the topic: nothing is judged, nothing is written. */
  mute?: string;
  /** What stops the gesture without naming a message. */
  stopped: string;
  /** The partition of each message; null: not known. */
  aimed: (number | null)[];
  /** Null: the partitions of the topic are not read yet. */
  total: number | null;
  place: (partition: number) => { broker: number | null; rack: string | null };
  /** Null: who reads is not known. */
  readers: number | null;
  /** Some consumer groups did not answer: those counted are a floor. */
  readersMissing?: boolean;
  /** Only this many partitions were asked, of a topic that has more: the count is a floor. 0 or absent: all were. */
  readersCapped?: number;
  /** The number of the first message left empty among others. */
  empty?: number;
  bytes: number;
  encoded: boolean;
  max: number;
  words: Words;
}

/** Past this many partitions, their count is said in place of their names. */
const NAMED = 3;

function verdict(i: TopInput): Verdict {
  const { t, tn } = i.words;
  const n = i.refusals.length;
  const bad = i.refusals.filter(Boolean).length;
  const schema = i.schema ? `${i.schema.subject} v${i.schema.version}` : '';
  if (i.end?.kind === 'lost') return { niveau: 'warn', nom: t('mprod.top.lost'), texte: t('mprod.top.maybe') };
  if (i.end?.kind === 'sent') return { niveau: 'note', nom: t('mprod.top.sent'), texte: t('mprod.top.nothingWritten') };
  if (i.end) {
    const { written, refused, unknown, at } = i.end;
    if (!refused && !unknown) return { niveau: 'ok', nom: tn('mprod.top.written', written, { n: num(written) }), texte: t('mprod.top.writtenAt', { at }) };
    const counts = [tn('produce.result.count.written', written), refused ? tn('produce.result.count.refused', refused) : '', unknown ? tn('produce.result.count.unknown', unknown) : ''];
    return { niveau: 'warn', nom: counts.filter(Boolean).join(', '), texte: t('mprod.top.notOneBlock') };
  }
  if (i.mute) return { niveau: 'mute', nom: t('mprod.top.mute'), texte: i.mute };
  if (bad && n === 1) return { niveau: 'bad', nom: tn('mprod.top.fields', i.refusals[0], { n: num(i.refusals[0]) }), texte: schema ? t('mprod.top.bySchema', { schema }) : '' };
  if (bad) {
    const first = i.refusals.findIndex(Boolean);
    return { niveau: 'bad', nom: tn('mprod.top.refusedOf', bad, { n: num(bad), total: num(n) }), texte: tn('mprod.top.toCorrect', i.refusals[first], { n: num(i.refusals[first]), m: first + 1 }) };
  }
  if (i.stopped) return { niveau: 'bad', nom: t('mprod.top.stopped'), texte: i.stopped };
  if (i.step === 'send') return { niveau: 'warn', nom: t('mprod.top.noUndo'), texte: t('mprod.top.stays') };
  if (!i.touched) return { niveau: 'note', nom: t('mprod.top.toWrite'), texte: t('mprod.top.start') };
  if (!i.checked) return { niveau: 'note', nom: t('mprod.top.writing'), texte: i.empty ? t('mprod.why.empty', { n: i.empty }) : '' };
  const nom = tn(schema ? 'mprod.top.conforming' : 'mprod.top.ready', n, { n: num(n) });
  return { niveau: 'ok', nom, texte: i.step === 'preview' ? t('mprod.top.serverChecked') : schema ? t('mprod.top.toSchema', { schema }) : t('mprod.top.nothingWritten') };
}

function partitions(i: TopInput): TopItem {
  const { t } = i.words;
  const known = [...new Set(i.aimed.filter((p): p is number => p !== null && p >= 0))];
  const testid = 'produce-top-partitions';
  if (!known.length) return { id: 'partitions', testid, valeur: '–', libelle: t(i.aimed.includes(-1) ? 'mprod.top.clientPicks' : 'mprod.top.notSaid') };
  if (i.aimed.length === 1) {
    const { broker, rack } = i.place(known[0]);
    const where = [broker === null ? '' : t('mprod.way.broker', { n: broker }), rack === null ? '' : t('mprod.way.rack', { rack })].filter(Boolean).join(', ');
    return { id: 'partitions', testid, valeur: `p${known[0]}`, libelle: where || t('mprod.way.noLeader') };
  }
  const total = i.total === null ? '–' : num(i.total);
  if (known.length > NAMED) return { id: 'partitions', testid, valeur: t('mprod.top.of', { n: num(known.length), total }), libelle: t('mprod.top.partitions') };
  const names = known.map((p) => `p${p}`);
  const valeur = names.length > 1 ? `${names.slice(0, -1).join(', ')} ${t('mprod.top.and')} ${names.at(-1)}` : names[0];
  return { id: 'partitions', testid, valeur, libelle: i.words.tn('mprod.top.among', known.length, { n: known.length, total }) };
}

export function topline(i: TopInput): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = i.words;
  const n = i.refusals.length;
  const bad = i.refusals.some(Boolean) || !!i.stopped;
  const mood = bad || i.step === 'draft' && !i.checked ? 'would' : 'will';
  const readers = readersItem(i.readers, !!i.readersMissing, i.readersCapped, () => tn(`mprod.top.${mood}Read`, n), i.words);
  const size: TopItem =
    !i.touched && i.fields !== null && i.schema
      ? { id: 'size', testid: 'produce-top-size', valeur: tn('mprod.top.fieldCount', i.fields, { n: num(i.fields) }), libelle: t('mprod.top.inSchema', { v: i.schema.version }) }
      : { id: 'size', testid: 'produce-top-size', valeur: bytes(i.bytes), libelle: t(i.encoded ? 'mprod.top.encoded' : 'mprod.top.typed', { max: bytes(i.max) }) };
  return { verdict: verdict(i), items: [partitions(i), readers, size] };
}

/** Who reads, as far as it is told: a count that lacks some coordinators is a floor, and no count is never 0. */
function readersItem(readers: number | null, missing: boolean, capped: number | undefined, label: (n: number) => string, { t, tn }: Words): TopItem {
  const id = { id: 'readers', testid: 'produce-top-readers' };
  if (missing || capped) return { ...id, valeur: readers ? `≥ ${num(readers)}` : '–', libelle: missing ? t('mprod.way.silent') : tn('mprod.way.firstOnly', capped!, { n: num(capped!) }) };
  return readers === null ? { ...id, valeur: '–', libelle: t('mprod.way.notTold') } : { ...id, valeur: num(readers), libelle: label(readers) };
}

/** Producing closed: what closes it, and what would be reached if it were open. Null and undefined: not read. */
export function closedTop(i: { why: 'role' | 'setting'; partitions: number | null; readers: number | null; readersMissing: boolean; readersCapped?: number; rate: number | undefined; words: Words }): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = i.words;
  return {
    verdict: { niveau: 'bad', nom: t('mprod.state.closed'), texte: t(i.why === 'role' ? 'mprod.closed.forRole' : 'mprod.closed.forAll') },
    items: [
      { id: 'partitions', testid: 'produce-top-partitions', valeur: i.partitions === null ? '–' : num(i.partitions), libelle: i.partitions === null ? t('mprod.closed.unread') : tn('mprod.closed.partitions', i.partitions) },
      readersItem(i.readers, i.readersMissing, i.readersCapped, () => tn('mprod.top.wouldRead', 1), i.words),
      { id: 'rate', testid: 'produce-top-rate', valeur: i.rate === undefined ? '–' : `${rate(i.rate)} msg/s`, libelle: t(i.rate === undefined ? 'mprod.closed.noRate' : 'mprod.closed.produced') },
    ],
  };
}

/** Seconds after a write at which the positions are read again: a consumer group rarely has read at once. */
const REREAD_AT = [5, 15, 30, 60];

/** The wait (ms) before the next reading, `made` having been made; null: no more, all have read or nobody looks. */
export function rereadIn(made: number, allRead: boolean, visible: boolean): number | null {
  if (allRead || !visible || made >= REREAD_AT.length) return null;
  return (REREAD_AT[made] - (REREAD_AT[made - 1] ?? 0)) * 1000;
}

/** The reading still to make after `made`, which a hidden page takes up when it comes back; null: none. */
export function leftToRead(made: number, allRead: boolean): number | null {
  return rereadIn(made, allRead, true) === null ? null : made + 1;
}

/** « Read »: the committed offset of the consumer group is past every message written. */
export function readWhole(log: Pick<TopicLog, 'partitions'>, group: string, written: { partition?: number; offset?: number }[]): boolean {
  return written.every((r) => (log.partitions.find((p) => p.partition === r.partition)?.groups?.find((g) => g.group === group)?.offset ?? -1) > r.offset!);
}
