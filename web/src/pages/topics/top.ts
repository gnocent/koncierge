// The verdict, the five figures, the counts of the axes, the object chosen and the advice of the Topics screen. Pure: the words are
// given, no Svelte, no DOM, no clock. It reads `summary` and the short rows of the list; a figure that is not known is a dash, never 0.
// Advice on the partitioning is that of the split view.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import { bytes } from '../../lib/format.ts';
import { count, DASH, hour, part, per, span, when } from '../../lib/groupSay.ts';
import type { ShortTopicRow, TopicsSummary } from '../../lib/api/topics';
import { RED_STATES as RED, stateRank, type TopicStateCode as StateCode } from '../../lib/topicState.ts';
import { estimated } from '../../lib/volume.ts';
import type { Lu } from './address.ts';

export interface Words {
  t: (key: string, vars?: Record<string, string | number>) => string;
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
}

/** What is read here of a short row of the list. */
export type TopicFact = Pick<ShortTopicRow, 'name' | 'family' | 'partitions' | 'offline' | 'under_replicated' | 'under_min_isr' | 'bytes' | 'rate' | 'read' | 'state' | 'reader' | 'live_readers' | 'erased' | 'erased_in_ms' | 'at_risk' | 'read_partial' | 'rate_partial' | 'size_partial' | 'no_reader'>;

export type { TopicsSummary };

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & {
  testid: string;
  /** The `state=` that the figure leads to. */
  state?: string;
};

/** How many topics a bubble names before it counts the rest. */
const NAMED = 5;

export function topline({ rows, summary, stale, now, narrow, words, readAt }: { rows: TopicFact[]; summary: TopicsSummary; stale?: number; /** The hour it is (s), for a reading of another day. */ now?: number; narrow: boolean; words: Words; readAt?: number }): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const s = summary;
  const of = (c: StateCode) => s.states[c] ?? 0;
  const total = count(s.total);
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `summary-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('tboard.top.unmeasured'), niveau: undefined } : {}),
  });

  const verdict = (): Verdict => {
    if (stale !== undefined) return { niveau: 'warn', nom: t('tboard.top.unreachable'), texte: t('tboard.top.since', { time: when(stale, now ?? stale) }) };
    if (!s.total) return { niveau: 'mute', nom: t('tboard.top.none'), texte: '' };
    const off = of('offline'), isr = of('under_min_isr');
    if (off || isr) {
      // A short row leaves a count of 0 out.
      const broken = rows.reduce((a, r) => a + ((off ? r.offline : r.under_min_isr) ?? 0), 0);
      const texte = [broken ? tn(off ? 'tboard.top.noLeader' : 'tboard.top.belowIsr', broken, { n: count(broken) }) : '', s.late ? tn('tboard.top.alsoLate', s.late) : ''].filter(Boolean).join(', ');
      return { niveau: 'bad', nom: tn(off ? 'tboard.top.offline' : 'tboard.top.underIsr', off || isr, { total }), texte };
    }
    const blind = of('unmeasured');
    const unsure = blind ? tn('tboard.top.blind', blind) : '';
    if (s.late) {
      const many = s.cause?.topics ?? 0;
      const texte = many > 2 ? t(many === s.late ? 'tboard.top.allBy' : 'tboard.top.manyBy', { n: count(many), group: s.cause!.group })
        : of('abandoned') ? tn('tboard.top.abandoned', of('abandoned')) : t('tboard.top.allOnline');
      return { niveau: 'bad', nom: tn('tboard.top.late', s.late, { total }), texte };
    }
    for (const [code, key] of [['under_replicated', 'underReplicated'], ['watch', 'watch']] as const)
      if (of(code)) return { niveau: 'warn', nom: tn(`tboard.top.${key}`, of(code), { total }), texte: unsure };
    if (blind) return { niveau: 'mute', nom: tn('tboard.top.blind', blind, { total }), texte: '' };
    const sound = of('ok') === s.total;
    return { niveau: 'ok', nom: tn(sound ? 'tboard.top.sound' : 'tboard.top.noFault', s.total, { total }), texte: sound ? t('tboard.top.soundWhy') : '' };
  };

  const rate = (v: number | undefined) => (v === undefined ? null : t('tboard.top.rate', { v: per(v) }));
  const none = of('no_reader');
  // A list at a past date shows one reading, not the minute asked: the figures say when it was taken.
  const stamp = readAt === undefined ? '' : t('tboard.top.readAt', { time: hour(readAt / 1000) });
  // What has no room on the line is said in the bubbles: the families and the biggest topic, the topics that nobody reads.
  const families = new Set(rows.map((r) => r.family ?? r.name)).size;
  const biggest = rows.reduce<TopicFact | undefined>((a, r) => ((r.bytes ?? -1) > (a?.bytes ?? -1) ? r : a), undefined);
  const unread = rows.filter((r) => r.state === 'no_reader').map((r) => r.name);
  const named = [unread.slice(0, NAMED).join(', '), unread.length > NAMED ? tn('tboard.top.andMore', unread.length - NAMED) : ''].filter(Boolean).join(' ');
  const items = [
    tile('size', s.bytes === undefined ? null : `${s.bytes_partial ? '≥ ' : ''}${bytes(s.bytes)}`, t(narrow ? 'tboard.top.sizeShort' : 'tboard.top.size'),
      { bulle: [biggest ? `${tn('tboard.top.families', families, { n: count(families) })} ${t('tboard.top.biggest', { name: biggest.name, size: bytes(biggest.bytes) })}` : '', s.hidden_bytes !== undefined && s.bytes !== undefined ? t('tboard.top.wholeSize', { v: bytes(s.bytes + s.hidden_bytes) }) : ''].filter(Boolean).join(' ') || undefined }),
    tile('produced', s.rate !== undefined && s.rate_partial ? t('tboard.atLeast', { v: rate(s.rate)! }) : rate(s.rate), s.bytes_rate === undefined ? t('tboard.top.produced') : t('tboard.top.producedBytes', { v: estimated(s.bytes_rate, s.bytes_rate_partial) }), { bulle: [s.hidden_rate !== undefined && s.rate !== undefined ? t('tboard.top.wholeRate', { v: rate(s.rate + s.hidden_rate)! }) : '', stamp].filter(Boolean).join(' ') || undefined }),
    tile('read', s.read !== undefined && s.read_partial ? t('tboard.atLeast', { v: rate(s.read)! }) : rate(s.read), tn('tboard.top.readBy', s.groups, { n: count(s.groups) }), stamp ? { bulle: stamp } : {}),
    ...(none ? [tile('unread', count(none), t('tboard.top.noReader'), { state: 'no_reader', ...(named ? { bulle: named } : {}) })] : []),
    tile('partitions', tn('tboard.top.partitions', s.partitions, { n: count(s.partitions) }), s.faulty_partitions ? t('tboard.top.toRepair', { n: count(s.faulty_partitions) }) : t('tboard.top.allReplicated'),
      s.faulty_partitions ? { niveau: 'bad', state: 'under_min_isr,under_replicated' } : {}),
  ];
  return { verdict: verdict(), items };
}

/** The topics that each axis names: read late, at risk of retention, to cut again. */
/** The entries without a topic to say: those read of this cluster, and none at a past date, the catalogue being today's. */
export const orphansSaid = (read: { cluster: string; n: number }, cluster: string, at: number | undefined) => (read.cluster === cluster && at === undefined ? read.n : 0);

export function axisCounts(s: TopicsSummary): { lag: number; retention: number; split: number } {
  return { lag: s.late, retention: s.at_risk, split: (s.split?.under ?? 0) + (s.split?.over ?? 0) };
}

/** The red topics, the worst state first, then the longest behind. */
const sick = (rows: TopicFact[]) =>
  rows.filter((r) => RED.includes(r.state)).sort((a, b) => stateRank(a.state) - stateRank(b.state) || (b.reader?.age_s ?? 0) - (a.reader?.age_s ?? 0));

/** The topic of the address; without it, one that the common cause holds, else the worst, else the biggest. */
export function choose(rows: TopicFact[], summary: TopicsSummary, lu: Lu | null): TopicFact | undefined {
  const asked = lu?.kind === 'topic' ? rows.find((r) => r.name === lu.name) : undefined;
  if (asked) return asked;
  const bad = sick(rows);
  const cause = summary.cause && summary.cause.topics > 2 ? summary.cause.group : undefined;
  return bad.find((r) => r.state === 'offline' || ((r.live_readers ?? 0) > 0 && (cause === undefined || r.reader?.group === cause)))
    ?? bad[0]
    ?? rows.reduce<TopicFact | undefined>((a, r) => (a === undefined || (r.bytes ?? 0) > (a.bytes ?? 0) || ((r.bytes ?? 0) === (a.bytes ?? 0) && r.partitions > a.partitions) ? r : a), undefined);
}

export interface Advice {
  texte: string;
  /** What the sentence sends to: the sheet of a topic or of a group, or the health of Koncierge. */
  topic?: string;
  group?: string;
  health?: boolean;
}

/** None at a past date: there is nothing to do about it. */
export function advice({ rows, summary, chosen, stale, past, words }: { rows: TopicFact[]; summary: TopicsSummary; chosen: TopicFact | undefined; stale?: number; past: boolean; words: Words }): Advice | null {
  const { t, tn } = words;
  if (past) return null;
  if (stale !== undefined) return { texte: t('tboard.advice.unreachable'), health: true };
  const off = rows.find((r) => r.offline);
  if (off) return { texte: tn('tboard.advice.offline', off.offline!, { topic: off.name, total: count(off.partitions) }), topic: off.name };
  const bad = sick(rows);
  if (!bad.length) {
    // The rows may be filtered: what the summary counts at fault is not « nothing ».
    const asking = ([...RED, 'under_replicated', 'watch'] as StateCode[]).reduce((a, c) => a + (summary.states[c] ?? 0), 0);
    const watched = rows.find((r) => r.state === 'under_replicated' || r.state === 'watch');
    if (watched) return { texte: t('tboard.advice.watch', { topic: watched.name }), topic: watched.name };
    if (asking) return { texte: tn('tboard.advice.filtered', asking, { n: count(asking) }) };
    const unread = summary.states.unmeasured ?? 0;
    if (unread) return { texte: tn('tboard.advice.unmeasured', unread, { n: count(unread) }) };
    const none = summary.states.no_reader ?? 0;
    return { texte: none ? tn('tboard.advice.noReader', none, { n: count(none) }) : t('tboard.advice.nothing') };
  }
  const cause = summary.cause;
  if (cause && cause.topics > 2) return { texte: tn('tboard.advice.cause', cause.topics, { group: cause.group, late: count(summary.late) }), group: cause.group };
  const r = chosen && RED.includes(chosen.state) ? chosen : bad[0];
  if (!r.reader || r.reader.stopped) return { texte: t('tboard.advice.abandoned', { topic: r.name }), topic: r.name };
  const age = span(r.reader.age_s);
  // What the topic reads is the sum of its readers: the share is that of the group only when it is alone.
  const read = r.live_readers === 1 && r.read !== undefined && r.rate ? t('tboard.advice.reads', { group: r.reader.group, p: part(r.read, r.rate), topic: r.name }) : t('tboard.advice.behind', { group: r.reader.group, age, topic: r.name });
  const end = r.erased ? t('tboard.advice.erased') : r.at_risk && r.erased_in_ms !== undefined ? t('tboard.advice.erasedIn', { d: span(r.erased_in_ms / 1000) }) : '';
  return { texte: end ? `${read} ${end}` : read, topic: r.name, group: r.reader.group };
}

/** What the card says of its rows. A page read for another filter concludes nothing: « none » is said of the filter it was read for. */
export function cardSays({ page, settled, rows, failed }: { page: boolean; settled: boolean; rows: number; failed: boolean }): 'reading' | 'failed' | 'rows' | 'none' {
  if (!page || (!rows && !settled)) return failed ? 'failed' : 'reading';
  return rows ? 'rows' : 'none';
}
