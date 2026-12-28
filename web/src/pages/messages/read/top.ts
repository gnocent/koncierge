// The verdict, the figures and the phrase of « Que faire ? » of the reader of messages: the first case that applies. Pure: the words
// are given, no Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import { bytes, dateTime, num, sinceSaid, timeOfDay } from '../../../lib/format.ts';
import { AGE_STEPS } from '../../../lib/groupDraw.ts';
import { count, DASH, per, span } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { Facts, Reader, Retyped } from './facts.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

/** `denied` and `closed` say why in the words of the screen; `failed`, in those of the server. */
export type Phase =
  | { kind: 'denied' | 'closed' | 'failed'; why: string }
  | { kind: 'running'; done?: number; total?: number }
  | { kind: 'read' };

/** The bounds of the reading made that the stop is said against. */
export interface Asked {
  until?: number;
  untilOffset?: number;
  around?: number;
  /** Every partition, or several of them. */
  merged: boolean;
  /** The consumer group whose position `around` comes from, with the one partition read. */
  group?: string;
  partition?: number;
}

interface Input {
  phase: Phase;
  /** Null: nothing was read yet. */
  facts: Facts | null;
  /** The tab of a topic: who reads takes the place of the keys. */
  topic: boolean;
  /** When the reading came back (ms). */
  readAt?: number;
  /** One partition alone was read: nothing to narrow to. */
  single?: boolean;
  asked?: Asked;
  /** The offset after the last one gone through. */
  next?: number;
  words: Words;
}

const windowed = (a?: Asked) => !!a && (a.until !== undefined || a.around !== undefined || a.untilOffset !== undefined);

/** Why the reading ends where it does when nothing is missing from it: the end of the window, a full page that goes on, a position. */
export function stopSaid(f: Pick<Facts, 'stopped' | 'count'>, asked: Asked | undefined, next: number | undefined, { t }: Words): string[] {
  if (!asked) return [];
  const stop =
    f.stopped === 'until'
      ? asked.until !== undefined
        ? t('messages.stopped.until', { date: dateTime(asked.until, true) })
        : next === undefined ? '' : t('messages.stopped.untilOffset', { offset: num(next - 1) })
      : f.stopped === 'limit' && f.count && (windowed(asked) || asked.merged)
        ? t('messages.stopped.limit', { n: num(f.count) })
        : '';
  const from = asked.group && asked.around !== undefined && asked.partition !== undefined ? t('messages.aroundFrom', { group: asked.group, offset: num(asked.around), p: asked.partition }) : '';
  return [stop, from].filter(Boolean);
}

const COMPLETE = new Set(['limit', 'end', 'until']);
const incomplete = (f: Facts) => !COMPLETE.has(f.stopped) || f.failed.length > 0 || f.unreadPartitions > 0;

/** The duration (ms) that the messages judged cover. */
const covered = (f: Facts) => (f.newest === null || f.oldest === null ? null : f.newest - f.oldest);
const spanOf = (ms: number) => (ms < 10_000 ? `${per(ms / 1000, 1)} s` : span(ms / 1000));

/** The consumer group that waits for the oldest message of the page, when it waits a minute or more. */
function late(f: Facts): (Reader & { level: 'warn' | 'bad' }) | null {
  const r = f.readers?.list.find((g) => g.since !== null);
  if (!r) return null;
  const age = (f.readers!.at - r.since!) / 1000;
  return age < AGE_STEPS[0] ? null : { ...r, level: age < AGE_STEPS[1] ? 'warn' : 'bad' };
}

const partitions = (l: number[]) => (l.length > 3 ? `${l.slice(0, 3).map((p) => `p${p}`).join(', ')}…` : l.map((p) => `p${p}`).join(', '));

function missing(f: Facts, { t, tn }: Words, asked?: Asked): string {
  const cut = t(`mread.top.stopped.${f.stopped}` as Parameters<typeof t>[0]);
  const why: string[] = COMPLETE.has(f.stopped) ? [] : [windowed(asked) ? `${cut} ${t('messages.beforeEnd')}` : cut];
  if (f.failed.length) why.push(t('mread.top.failedParts', { parts: partitions(f.failed) }));
  if (f.unreadPartitions) why.push(tn('mread.top.unreadParts', f.unreadPartitions));
  return why.join(' · ');
}

/** « lus à 14:02 », with the day when the reading is not of today. */
function readAtSaid({ readAt, facts: f, words: { t, tn } }: Input): string {
  if (readAt === undefined || !f) return '';
  const time = sinceSaid(readAt, Date.now(), (day, at) => t('mread.top.onDay', { day, time: at }));
  return tn('mread.top.readAt', f.judged, { when: time === timeOfDay(readAt) ? t('mread.top.atTime', { time }) : time });
}

/** What a reading leaves aside is said under the verdict; values that are not JSON take its green away. */
function verdict(input: Input): Verdict {
  const v = found(input);
  const f = input.facts;
  if (input.phase.kind !== 'read' || !f) return v;
  const { t, tn } = input.words;
  // Where it ends against what was asked goes to the bubble: the line of the verdict has no room for it.
  const bulle = stopSaid(f, input.asked, input.next, input.words).join(' · ');
  const more = [f.notJson ? tn('mread.top.notJson', f.notJson, { n: num(f.notJson) }) : '', f.onePerPartition ? t('messages.cost.note.one_per_partition') : '', readAtSaid(input)];
  return { ...v, ...(bulle ? { bulle } : {}), niveau: f.notJson && v.niveau !== 'bad' ? 'warn' : v.niveau, texte: [v.texte, ...more].filter(Boolean).join(' · ') };
}

function found({ phase, facts: f, topic, words, asked }: Input): Verdict {
  const { t, tn } = words;
  if (phase.kind === 'denied' || phase.kind === 'closed') return { niveau: 'bad', nom: t(`mread.top.${phase.kind}`), texte: phase.why };
  if (phase.kind === 'failed') return { niveau: 'bad', nom: t('mread.top.failed'), texte: phase.why };
  if (phase.kind === 'running') {
    const done = phase.done === undefined || phase.total === undefined ? '' : tn('mread.list.progress', phase.done, { done: phase.done, total: phase.total });
    return { niveau: 'note', nom: t('mread.top.running'), texte: done };
  }
  if (!f) return { niveau: 'note', nom: t('mread.top.notYet'), texte: '' };
  const judged = () => {
    const ms = covered(f);
    return ms === null ? tn('mread.top.judgedOnly', f.judged, { n: num(f.judged) }) : t('mread.top.judged', { n: num(f.judged), span: spanOf(ms) });
  };
  if (!f.count) {
    return incomplete(f)
      ? { niveau: 'warn', nom: t('mread.top.nothingPart'), texte: `${judged()} · ${missing(f, words, asked)}` }
      : { niveau: 'note', nom: t('mread.top.nothing'), texte: judged() };
  }
  if (incomplete(f)) return { niveau: 'warn', nom: t('mread.top.incomplete', { n: num(f.count) }), texte: `${judged()} · ${missing(f, words, asked)}` };
  if (f.unreadable.length === f.count) return { niveau: 'bad', nom: tn('mread.top.read', f.count), texte: t('mread.top.noneReadable') };
  const behind = topic ? late(f) : null;
  if (behind) return { niveau: behind.level, nom: tn('mread.top.unread', behind.unread, { total: num(behind.known) }), texte: t('mread.top.by', { group: behind.group }) };
  const read = tn('mread.top.read', f.count);
  if (f.toLook) {
    const what = f.lacks.map((l) => t('mread.top.without', { n: l.messages, field: l.fields[0], parts: partitions(l.partitions) }));
    if (f.unreadable.length) what.push(tn('mread.top.unreadable', f.unreadable.length));
    if (f.broken.length) what.push(tn('mread.top.broken', f.broken.length));
    if (f.plain) what.push(tn('mread.top.plain', f.plain));
    return { niveau: 'warn', nom: `${read}, ${tn('mread.top.look', f.toLook)}`, texte: what.join(' ; ') };
  }
  // Documents that each have their shape: said as a fact, neither good nor to look at.
  if (f.variable) {
    const shapes = f.tooMany ? t('mread.top.variableMany') : tn('mread.top.variable', f.shapes, { n: num(f.shapes) });
    return { niveau: 'note', nom: read, texte: f.plain ? `${shapes}, ${tn('mread.top.plain', f.plain)}` : shapes };
  }
  const fine = f.hiddenWhole === f.count ? 'mread.top.hidden' : f.shapes === 1 && f.shaped === f.count ? 'mread.top.fine' : 'mread.top.readable';
  const texte = f.plain ? `${t('mread.top.readable')}, ${tn('mread.top.plain', f.plain)}` : t(fine);
  return { niveau: 'ok', nom: read, texte };
}

/** « n : texte 3 fois, objet 1 fois ». */
export const retypedSaid = (r: Retyped, { t, tn }: Words): string =>
  t('mread.retyped', { field: r.field, types: r.types.map((x) => tn('mread.retyped.times', x.n, { genre: t(`mread.genre.${x.genre}`), n: x.n })).join(', ') });

function figures({ facts: f, topic, words }: Input): TopItem[] {
  const { t, tn } = words;
  if (!f || !f.count) return [];
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}, why?: string): TopItem => ({
    id, testid: `messages-top-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: why, niveau: undefined } : {}),
  });
  const ms = covered(f);
  const judged = t('mread.fig.judgedOnly');
  const schemas = f.schemasMasked ? t('mread.fig.schemasMasked') : f.schemas.length === 1 ? t('mread.fig.schema', { id: f.schemas[0] }) : f.schemas.length ? tn('mread.fig.schemas', f.schemas.length) : t('mread.fig.noSchema');
  const items = [
    tile('covered', ms === null ? null : spanOf(ms), t('mread.fig.covered', { time: f.newest === null ? DASH : timeOfDay(f.newest, true) })),
    tile('size', f.size === null ? null : `${f.size.sketch ? '≈ ' : ''}${bytes(f.size.median)}`, t('mread.fig.median', { most: f.size === null ? DASH : bytes(f.size.most) }), { bulle: judged }),
    tile('shapes', f.shapes ? tn('mread.fig.shapeCount', f.shapes) : null, f.tooMany ? [t('mread.fig.tooMany'), f.schemas.length ? schemas : ''].filter(Boolean).join(' · ') : schemas, { bulle: [f.schemasMasked ? t('messages.stats.schemas.masked') : judged, ...f.retyped.map((r) => retypedSaid(r, words))].join(' · '), ...(f.lacks.length ? { niveau: 'warn' } : {}) }, f.tooMany ? t('mread.fig.tooManyWhy') : f.schemasMasked ? t('messages.stats.schemas.masked') : t(f.hiddenWhole === f.count ? 'mread.top.hidden' : 'mread.fig.noShape')),
  ];
  if (f.masked.length) items.push(tile('masked', count(f.masked.length), tn('mread.fig.masked', f.masked.length), { bulle: f.masked.map((m) => `${m.field} : ${m.rule}`).join(', ') }));
  if (!topic) {
    items.push(f.keys.masked ? tile('keys', DASH, t('mread.fig.keysMasked')) : tile('keys', count(f.keys.distinct), t('mread.fig.keys')));
  } else if (!f.readers) {
    items.push(tile('readers', null, t('mread.fig.upToDate'), {}, t('mread.say.readersUnknown')));
  } else if (!f.readers.total) {
    items.push(tile('readers', t('mread.fig.noReader'), t('mread.fig.upToDate')));
  } else {
    // A consumer group of which no position is known counts neither way.
    const known = f.readers.list.filter((g) => g.known);
    const unknown = f.readers.total - known.length;
    const behind = late(f);
    items.push(tile('readers', known.length ? t('mread.readers.ofN', { n: known.filter((g) => !g.unread).length, total: known.length }) : null, t('mread.fig.upToDate'), {
      ...(unknown ? { bulle: tn('mread.fig.unknownReaders', unknown) } : {}),
      ...(behind ? { niveau: behind.level } : {}),
    }, t('mread.say.readersUnknown')));
  }
  return items;
}

export const topline = (input: Input): { verdict: Verdict; items: TopItem[] } => ({
  verdict: verdict(input),
  items: input.phase.kind === 'read' ? figures(input) : [],
});

/** « Que faire ? » of a reading that is not open: what to ask for, and whom: the team of the topic for the role, else who administers. */
export function refusedAdvice(kind: 'denied' | 'closed', cluster: string, team: string | undefined, { t }: Input['words']): string {
  if (kind === 'closed') return t('mread.refused.adviceClosed', { cluster });
  return team ? t('mread.refused.adviceTeam', { cluster, team }) : t('mread.refused.advice', { cluster });
}

/** « Que faire ? »; null when the screen says it otherwise (refused, closed, failed). */
export function advice({ phase, facts: f, topic, single, words }: Input): string | null {
  const { t, tn } = words;
  if (phase.kind === 'running') return t('mread.advice.wait');
  if (phase.kind !== 'read') return null;
  if (!f) return t('mread.advice.read');
  if (incomplete(f)) {
    const h = f.heaviest;
    // One partition is worth reading alone when it holds more than half of what was found.
    return !single && h && h.messages * 2 > f.count && f.count > 1 ? t('mread.advice.narrow', { p: h.partition, k: h.messages, n: f.count }) : t('mread.advice.goOn');
  }
  if (!f.count) return t(f.notJson && f.notJson === f.judged ? 'mread.advice.notJson' : 'mread.advice.widen');
  const l = f.lacks[0];
  if (l) {
    const vars = { n: l.messages, field: l.fields[0], parts: partitions(l.partitions), producer: l.producer ?? '' };
    return tn(l.producer === undefined ? 'mread.advice.lack' : 'mread.advice.producer', l.messages, vars);
  }
  const behind = topic ? late(f) : null;
  if (behind) return t('mread.advice.group', { group: behind.group, n: num(behind.unread) });
  if (f.unreadable.length) return t('mread.advice.unreadable');
  if (f.broken.length) return t('mread.advice.broken');
  // On the tab of a topic, « nothing » is for the topic to say, under what it has to say itself.
  if (f.variable && !f.notJson) return topic ? null : t('mread.advice.variable');
  if (!f.notJson && f.retyped[0]) return t('mread.advice.retyped', { field: f.retyped[0].field });
  return f.notJson ? t('mread.advice.notJson') : topic ? null : t('mread.advice.nothing');
}
