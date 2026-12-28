// What the address of the screen asks to read, and how the sentence says it. Pure: the query and what the collection knows are given.
import { costLevel } from './back.ts';
import type { ReadEstimate } from '../../../lib/api/messages';
import { bytes, duration, fullRate, num, rate, shortDate, shortTime, timeOfDay } from '../../../lib/format';
import { t, tn } from '../../../lib/i18n';
import { CAPS, LASTS, partsOf, spanMs, type Address } from '../../../lib/messages/address';
import { formatOf } from '../../../lib/messages/keyFormat';
import type { ReadRequest } from '../../../lib/messages/reader.svelte';
import { INTERNAL_FORMATS } from '../../../lib/messages/valueFormat';
import { fromParams, plain } from '../../../lib/messages/where';
import { short } from './where';
import type { Piece } from '../say';
import type { Picto } from '../../../lib/pictos';

/** `kept`: the format of the keys that the browser holds for the topic, taken when the address says none. */
export function addressOf(query: URLSearchParams, kept: string): Address {
  const text = (k: string) => query.get(k) ?? '';
  const number = (k: string) => {
    const v = query.get(k);
    return v === null || v === '' || !Number.isFinite(Number(v)) ? undefined : Number(v);
  };
  const parts = partsOf(query.get('partition'));
  const everyPart = !!parts || query.get('partition') === 'all';
  const partition = everyPart ? undefined : number('partition');
  const [key, value, header, field, decoded, where] = ['key', 'value', 'header', 'field', 'decoded', 'where'].map(text);
  return {
    partition,
    everyPart,
    parts,
    placed: partition !== undefined || everyPart,
    cursor: query.get('cursor') ?? undefined,
    offset: number('offset'),
    from: number('from'),
    fromSpan: spanMs(query.get('from')) !== undefined ? text('from') : undefined,
    until: number('until'),
    untilOffset: number('until_offset'),
    around: number('around'),
    aroundBefore: number('before') ?? 10,
    aroundAfter: number('after') ?? 40,
    key,
    value,
    group: query.get('group') ?? undefined,
    header,
    field,
    decoded,
    where,
    filtered: !!(key || value || header || field || decoded || where),
    limit: CAPS.find((c) => c === number('limit')) ?? CAPS[0],
    last: LASTS.find((c) => c === number('last')),
    keyAs: query.has('key_as') ? formatOf(query.get('key_as')) : kept,
    valueAs: INTERNAL_FORMATS.find((f) => f === query.get('value_as')) ?? '',
    schemaContext: text('schema_context'),
    tail: query.get('tail') === '1',
    wait: query.get('wait') === '1',
  };
}

/** The N of the last messages that the address asks: said by it, or the default of a sentence that says no place at all. */
export function lastOf(a: Address): number | undefined {
  const placed = a.offset !== undefined || a.around !== undefined || a.untilOffset !== undefined || a.from !== undefined || a.fromSpan !== undefined || a.until !== undefined || a.cursor !== undefined;
  return a.last ?? (placed ? undefined : CAPS[0]);
}

/**
 * What « Lire » asks. A sentence that names no partition reads them all; an offset means nothing there, and is left aside. A span
 * (« -PT15M ») is counted from `now`.
 */
export function requestOf(a: Address, cluster: string, name: string, now: number): ReadRequest {
  const partition = a.partition ?? 'all';
  const span = a.fromSpan ? spanMs(a.fromSpan) : undefined;
  const from = span === undefined ? a.from : now - span;
  const every = partition === 'all';
  let last = lastOf({ ...a, from, fromSpan: undefined });
  if (every && from === undefined && a.until === undefined && a.cursor === undefined) last ??= CAPS[0];
  const { key, value, header, field, decoded, where, limit, keyAs, valueAs, schemaContext } = a;
  return {
    cluster,
    name,
    partition,
    ...(a.parts ? { parts: a.parts } : {}),
    offset: every ? undefined : a.offset,
    from,
    until: a.until,
    ...(a.fromSpan ? { span: a.fromSpan } : {}),
    untilOffset: every ? undefined : a.untilOffset,
    around: every ? undefined : a.around,
    before: a.aroundBefore,
    after: a.aroundAfter,
    cursor: every ? a.cursor : undefined,
    key,
    value,
    header,
    field,
    decoded,
    where,
    limit,
    last,
    keyAs: keyAs as ReadRequest['keyAs'],
    valueAs: valueAs as ReadRequest['valueAs'],
    schemaContext,
  };
}

/** What the sentence says beside the address: from the log, the estimate and the last reading. */
export interface Known {
  topic: string;
  /** The partitions of the topic; absent while not known. */
  partitions?: number;
  estimate?: ReadEstimate | null;
  /** The fields that the last reading found. */
  fields?: number;
}

/** Where the reading starts, and its end when one is asked. */
function windowOf(a: Address): string {
  const when = (ms: number) => `${shortDate(ms)} ${shortTime(ms)}`;
  const since = a.offset !== undefined ? `offset ${num(a.offset)}` : a.from !== undefined ? timeOfDay(a.from) : a.fromSpan ? duration(spanMs(a.fromSpan)!) : '';
  if (a.until === undefined) return since && t('mread.say.since', { time: since });
  if (a.offset === undefined && a.from !== undefined) return t('mread.say.between', { from: when(a.from), to: when(a.until) });
  return [since && t('mread.say.since', { time: since }), t('mread.say.to', { to: when(a.until) })].filter(Boolean).join(', ');
}

export function piecesOf(a: Address, k: Known): (Piece & { icon: Picto })[] {
  const e = k.estimate;
  const last = lastOf(a);
  const what: Pick<Piece, 'title' | 'short' | 'sub'> = a.tail
    ? { title: t('mread.say.tail'), sub: t('mread.say.tailSub') }
    : a.around !== undefined
      ? { title: t('mread.say.around', { offset: num(a.around) }), sub: `p${a.partition ?? 0}` }
      : last !== undefined
        ? { title: tn('mread.say.last', last), short: tn('mread.say.lastShort', last), sub: e?.notes?.includes('one_per_partition') ? t('mread.say.onePer') : e?.rate ? t('mread.say.lasts', { d: duration((last / e.rate) * 1000) }) : '' }
        : {
            title: tn('mread.say.most', a.limit),
            short: t('mread.say.mostShort', { n: num(a.limit) }),
            sub: windowOf(a),
          };

  const total = k.partitions;
  const count = total === undefined ? '' : tn('mread.say.parts', total);
  const parts: Pick<Piece, 'title' | 'short' | 'sub'> = a.parts
    ? { title: a.parts, sub: count }
    : a.partition !== undefined
      ? { title: `p${a.partition}`, sub: count }
      : { title: t('mread.say.allParts'), short: t('mread.say.allPartsShort'), sub: total === undefined ? '' : e?.brokers ? tn('mread.say.brokers', e.brokers, { parts: count }) : count };

  const blocks = fromParams(a);
  const conditions = [...blocks.and, ...blocks.or];
  const where: Pick<Piece, 'title' | 'sub' | 'tip'> = {
    tip: plain(blocks) || undefined,
    title: !conditions.length ? t('mread.say.noWhere') : conditions.length > 1 ? t('mread.say.andMore', { cond: short(conditions[0]), n: conditions.length - 1 }) : short(conditions[0]),
    sub: k.fields === undefined ? t('mread.say.allMessages') : tn('mread.say.fields', k.fields),
  };

  return [
    { id: 'what', lead: t('mread.say.read'), icon: 'stopwatch', ...what },
    {
      id: 'topic',
      lead: t('mread.say.of'),
      icon: 'messages',
      cut: 'name',
      title: k.topic || t('mread.say.noTopic'),
      sub: !k.topic ? t('mread.say.choose') : e?.rate !== undefined ? t('mread.topics.rate', { r: rate(e.rate) }) : '',
    },
    { id: 'partitions', lead: t('mread.say.on'), icon: 'checklist', ...parts },
    { id: 'where', lead: conditions.length ? t('mread.say.where') : '', icon: 'filter', cut: conditions.length ? 'condition' : undefined, ...where },
  ];
}

/** The two lines beside « Lire »: what it goes through, and how long at most. */
/** Everything the estimate says, one line each, for the bubble of the cost. */
export function costDetail(e: ReadEstimate | null | undefined, tail: boolean): string | undefined {
  if (!e || e.refusal) return undefined;
  const line = (k: Parameters<typeof t>[0], v: string) => `${t(k)} : ${v}`;
  const unknown = t('messages.cost.unknown');
  const lines = [t('messages.costFrom')];
  const flow = e.rate === undefined || e.mean_size === undefined ? undefined : e.rate * e.mean_size;
  if (tail) {
    lines.push(line('messages.cost.rate', e.rate === undefined ? unknown : `≈ ${fullRate(e.rate)}`));
    lines.push(line('messages.cost.networkPerSecond', flow === undefined ? unknown : `≈ ${bytes(flow)}${t('messages.cost.perSecond')}`));
    if (e.partitions > 1) lines.push(t('messages.cost.tailOne', { n: num(e.partitions) }));
  } else {
    if (e.messages !== undefined) lines.push(line(e.mode === 'date' ? 'messages.cost.scanned' : 'messages.cost.read', num(e.messages)));
    if (e.kept !== undefined) lines.push(line('messages.cost.kept', t('messages.cost.atMost', { n: num(e.kept) })));
    lines.push(line('messages.cost.network', e.bytes === undefined ? unknown : `≈ ${bytes(e.bytes)}`));
    if (e.rate !== undefined) lines.push(line('messages.cost.rate', `≈ ${fullRate(e.rate)}`));
    // With more partitions than messages asked, the note of the estimate says how they are shared.
    if (e.mode === 'last' && e.partitions > 1 && !e.notes?.includes('one_per_partition')) lines.push(t('messages.lastShared', { parts: tn('mread.say.parts', e.partitions, { n: num(e.partitions) }) }));
    if (e.messages !== undefined && e.rate) lines.push(line('messages.cost.span', `≈ ${duration(Math.max(1000, (e.messages / e.rate) * 1000))}`));
  }
  lines.push(line('messages.cost.parts', e.brokers > 0 ? tn('messages.cost.onBrokers', e.brokers, { parts: num(e.partitions) }) : num(e.partitions)));
  lines.push(line('messages.cost.time', t('messages.cost.atMost', { n: duration(e.duration_ms) })));
  for (const s of e.stops_on ?? []) lines.push(t(`messages.cost.stop.${s}`));
  for (const n of e.notes ?? []) lines.push(t(`messages.cost.note.${n}`));
  return lines.join('\n');
}

export function costOf(topic: string, e: ReadEstimate | null | undefined): [string, string] {
  if (!topic) return [t('mread.say.nothingYet'), t('mread.say.beforeGo')];
  if (!e) return ['—', ''];
  const level = costLevel(e.bytes);
  return [e.bytes === undefined ? '—' : `≈ ${bytes(e.bytes)}${level ? `, ${t(`donnees.cost.${level}`)}` : ''}`, t('mread.say.atMost', { d: duration(e.duration_ms) })];
}
