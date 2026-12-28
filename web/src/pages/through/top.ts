// The answer and the figures at the head of the Activity tab of a broker, a machine or a rack: the first case that applies. Pure: the
// words are given, no Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0; « as usual » is only said
// with a usual, and never in green.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { Rates, Scope, Through } from '../../lib/api/through.ts';
import { bytes, sinceClock } from '../../lib/format.ts';
import { about, DASH } from '../../lib/groupSay.ts';
import { pctSign, THRESHOLD } from '../../lib/usual.ts';
import { blind, fold, measured, minimum, period, reach, recent, share, unreadable, signed, type DiskSeries, type Words } from './bands.ts';

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

export interface TopInput {
  scope: Scope;
  /** The id of the broker, the name of the machine or of the rack. */
  name: string;
  answer: Through;
  words: Words;
  /** Of a broker alone, from its own page (ms). */
  mute?: number;
  lost?: { since: number | null; /** Still running, set aside by the controller. */ fenced?: boolean };
  /** How many times its neighbours a broker writes, as the server judged it. */
  times?: number;
  disks?: DiskSeries[];
  /** The brokers of a machine or a rack that are lost. */
  gone?: ReadonlyMap<number, unknown>;
}

const HOUR = 3_600_000;
const mean = (l: Rates) => {
  const v = l.filter((x): x is number => x !== null);
  return v.length ? v.reduce((a, b) => a + b, 0) / v.length : null;
};

/** How much less is read now than in the hour before an instant of the window; null when one of the two is not known. */
function drop(a: Through, since: number): number | null {
  const read = a.flow.read_unknown ? undefined : a.flow.read;
  if (!read || since <= a.from) return null;
  const step = (a.to - a.from) / a.cols;
  const hour = Math.max(1, Math.round(HOUR / step));
  const cut = Math.floor((since - a.from) / step);
  const before = mean(read.slice(Math.max(0, cut - hour), cut)), now = mean(read.slice(-hour));
  return before && now !== null ? 1 - now / before : null;
}

/** The part of what was read before an instant that the consumer groups stopped since then were reading, as far as their lines tell. */
function theirs(a: Through, since: number): number {
  const step = (a.to - a.from) / a.cols;
  const hour = Math.max(1, Math.round(HOUR / step));
  const cut = (ms: number) => Math.floor((ms - a.from) / step);
  const before = (l: Rates | undefined, ms: number) => mean((l ?? []).slice(Math.max(0, cut(ms) - hour), cut(ms))) ?? 0;
  const all = before(a.flow.read, since);
  const lost = (a.groups?.rows ?? []).filter((g) => g.stopped_at !== undefined && g.stopped_at > a.from).reduce((s, g) => s + before(g.read, g.stopped_at!), 0);
  return all ? lost / all : 0;
}

/** A name longer than this leaves no room to the figures beside the verdict. */
const LONG = 20;

/** The line that carries most: the server names it apart, for the lines given are those out of their usual first. */
export const firstTopic = (a: Through) => a.topics?.first ?? [...(a.topics?.rows ?? [])].sort((p, q) => (q.share ?? 0) - (p.share ?? 0))[0];

/** `health`: the verdict is about the neighbours, which Health shows. */
export function topline(input: TopInput): { verdict: Verdict; health: boolean; items: TopItem[] } {
  const { scope, answer: a, words, lost } = input;
  const { t, tn } = words;
  const { flow } = a;
  const now = a.to;
  const clock = (ms: number) => sinceClock(ms, now);
  const perSecond = (v: number) => t('through.perSecond', { v: bytes(v) });
  const n = reach(a);
  const last = (l: Rates | undefined) => recent(l, null, n);
  const brokers = a.brokers ?? [];
  const latest = [...brokers].sort((p, q) => (last(q.written) ?? 0) - (last(p.written) ?? 0));
  const all = latest.reduce((s, b) => s + (last(b.written) ?? 0), 0);
  const biggest = all ? latest[0] : undefined;
  const living = brokers.filter((b) => !input.gone?.has(b.id)).length;
  const part = biggest && !blind(brokers, input.gone, null, n) ? last(biggest.written)! / all : null;
  const uneven = part !== null && living > 1 && part >= 2 / living;
  const rackShare = scope === 'rack' && a.racks?.state === 'ok' ? last(a.racks.rows?.find((r) => r.name === input.name)?.share) : null;
  const expected = a.racks?.expected;

  let health = false;
  const answer = (): Verdict => {
    const say = (niveau: Verdict['niveau'], nom: string, texte: string): Verdict => ({ niveau, nom, texte });
    if (lost?.fenced) return say('bad', lost.since === null ? t('hbroker.fenced') : t('hbroker.fencedSince', { time: clock(lost.since) }), t('hbroker.fencedWhat'));
    if (lost) {
      const name = t(`through.top.lost.${scope}`);
      if (lost.since === null) return say('bad', name, scope === 'broker' ? t('through.top.lost.what') : '');
      return scope === 'broker'
        ? say('bad', t('through.top.lost.since', { time: clock(lost.since) }), t('through.top.lost.what'))
        : say('bad', name, t('through.top.odd.since', { time: clock(lost.since) }));
    }
    const silent = brokers.find((b) => b.mute_since !== undefined);
    const mute = input.mute ?? silent?.mute_since;
    if (mute !== undefined) {
      const seen = last(silent ? silent.written : flow.written) !== null;
      return say('warn', silent ? t('through.top.muteBroker', { id: silent.id }) : t('through.top.mute'), t(seen ? 'through.top.mute.estimated' : 'through.top.mute.blind', { time: clock(mute) }));
    }
    // What took off: the lines out of their usual, and those that a family or the others add up.
    const rows = a.topics?.rows ?? [];
    const own = rows.filter((r) => r.kind === 'topic' && (r.odd || r.odd_since !== undefined));
    const inside = [...rows.filter((r) => r.kind !== 'topic').map((r) => r.odd), a.topics?.others?.odd].filter((o) => !!o?.n);
    const count = own.length + inside.reduce((s, o) => s + o!.n!, 0);
    if (count) {
      const first = own[0] ? { name: own[0].key, ratio: own[0].ratio, since: own[0].odd_since } : { name: inside[0]!.topic ?? '', ratio: inside[0]!.ratio, since: undefined };
      const times = first.ratio === undefined ? '' : t('through.top.more', { x: fold(first.ratio) });
      if (count > 1) return say('warn', tn('through.top.odd', count), times && t('through.oddIn', { topic: first.name, x: fold(first.ratio!) }));
      const already = first.since !== undefined && first.since <= a.from ? t('through.top.odd.before', { time: clock(a.from) }) : '';
      const since = first.since === undefined ? '' : already || t('through.top.odd.since', { time: clock(first.since) });
      const said = [times, already].filter(Boolean).join(', ') || since;
      // A long name would cut the figures: it goes under.
      return first.name.length > LONG
        ? { ...say('warn', t('through.top.odd.long'), [first.name, times || since].filter(Boolean).join(', ')), bulle: already || undefined }
        : say('warn', t('through.top.odd.one', { name: first.name }), said);
    }
    const stopped = (a.groups?.rows ?? []).filter((g) => g.stopped_at !== undefined && g.stopped_at > a.from).sort((p, q) => p.stopped_at! - q.stopped_at!);
    if (stopped.length) {
      const since = stopped[0].stopped_at!;
      const less = drop(a, since);
      // The cause is only named when what they were reading is a twentieth of it: a night alone lowers the traffic too.
      if (less !== null && less >= 0.05 && theirs(a, since) >= 0.05) return say('warn', t('through.top.less', { p: share(less) }), tn('through.top.less.stopped', a.groups!.stopped, { time: clock(since) }));
    }
    const { ratio } = flow;
    if (ratio === undefined) {
      const written = last(flow.written);
      const usual = last(flow.usual?.written);
      if (written === null || (flow.usual?.written && usual !== 0)) return say('mute', t('through.top.unknown'), t('through.hole'));
      if (!flow.usual?.written) return say('note', t('through.top.steady'), t(flow.estimated ? 'through.top.steady.estimated' : 'through.top.steady.what'));
      // Nothing is written at this hour as a rule: no number of times says it.
      if (written > 0) return say('warn', t('through.top.fromNothing'), t('through.top.fromNothing.what'));
    }
    if (ratio !== undefined && (ratio >= 2 || ratio <= 0.5)) {
      const usual = last(flow.usual?.written);
      return say('warn', ratio > 1 ? t('through.top.more', { x: fold(ratio) }) : t('through.top.fewer'), usual === null ? '' : t('through.top.ordinary', { v: perSecond(usual) }));
    }
    // From a quarter away it is no longer « as usual », the rule of every screen (lib/usual.ts). The ratio is of the last hour, or of
    // the last column when it is longer.
    const gap = ratio === undefined ? 0 : Math.round((ratio - 1) * 100);
    const away = Math.abs(gap) >= THRESHOLD;
    const step = (a.to - a.from) / a.cols;
    let but = away
      ? t('through.top.gap', { pct: `${pctSign(gap)}${Math.abs(gap)}`, d: about((Math.max(1, Math.floor(HOUR / step)) * step) / 1000) })
      : t('through.top.usual.what');
    // What stands out qualifies a calm answer, and adds to one above its usual.
    const more = away && gap > 0 ? 'also' : 'usual';
    if (scope === 'broker' && input.times !== undefined && input.times >= 2) {
      health = true;
      but = t(`through.top.${more}.neighbours`, { x: fold(Math.floor(input.times)) });
    } else if (scope === 'machine' && uneven) but = t(`through.top.${more}.uneven`);
    else if (rackShare !== null && expected && rackShare >= 2 * expected) but = t(`through.top.${more}.part`, { x: fold(rackShare / expected) });
    return say('note', t(!away ? 'through.top.usual' : gap > 0 ? 'through.top.above' : 'through.top.below'), but);
  };
  const verdict = answer();

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id,
    testid: `through-${id}`,
    libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, niveau: undefined } : {}),
  });
  // A sum: estimated is « ≈ », with a broker or a size left out it is a minimum, both at once « ≥ ».
  const sum = (v: number | null) => {
    if (v === null) return null;
    if (flow.partial) return flow.estimated ? `≥ ${perSecond(v)}` : t('through.atLeast', { v: perSecond(v) });
    return (flow.estimated ? '≈ ' : '') + perSecond(v);
  };
  const moved = (id: 'written' | 'read') => {
    const cells = id === 'read' && flow.read_unknown ? undefined : flow[id];
    const why = id === 'read' && flow.read_unknown ? t(`through.read.${flow.read_unknown}`) : undefined;
    if (lost) return tile(id, t('through.nothing'), t(`through.top.nothing.${id}`));
    const usual = last(flow.usual?.[id]);
    // Under the figure read, the unit is not said twice: the line would be cut at 1280 px.
    const label = usual === null ? t(`through.top.${id}Bare`) : t(`through.top.${id}`, { v: id === 'read' ? bytes(usual) : perSecond(usual) });
    return tile(id, sum(last(cells)), label, { bulle: why });
  };

  const late = () => {
    const g = a.groups;
    if (unreadable(a)) return tile('groups', t('through.top.unreadable'), tn('through.top.groups', g!.total));
    if (g?.total === 0) return tile('groups', t('through.top.nobody'), t('through.top.nobodyReads'));
    return tile('groups', g ? t('through.top.lateOf', { late: g.late, total: g.total }) : null, tn('through.top.late', g?.total ?? 0), { niveau: g?.late ? 'bad' : undefined });
  };
  const disk = () => {
    const changes = (input.disks ?? []).map((d) => {
      const first = d.cells.find((v) => v !== null);
      return d.now === null || first === undefined || first === null ? null : d.now - first;
    });
    const known = changes.length > 0 && changes.every((c) => c !== null);
    const about = input.mute === undefined ? '' : '≈ ';
    return tile('disk', known ? about + signed(changes.reduce<number>((s, c) => s + c!, 0)) : null, t(scope === 'broker' ? 'through.top.disk' : 'through.top.disks', { period: input.disks?.length ? measured(a, input.disks[0].cells, words).over : period(a, words) }));
  };
  const broker = () =>
    tile(
      'broker',
      biggest && part !== null ? t('through.top.broker', { broker: t('through.row.broker', { id: biggest.id }), p: share(part) }) : null,
      t('through.top.even', { p: share(1 / Math.max(1, living)) }),
      { niveau: uneven ? 'warn' : undefined },
    );

  let items: TopItem[];
  if (scope === 'broker') {
    const top = firstTopic(a);
    const kind = top?.kind === 'family' ? 'family' : 'topic';
    const known = a.topics?.unsized ? 'Known' : '';
    items = [moved('written'), moved('read'), tile('topic', top?.share === undefined ? null : share(top.share), t(`through.top.${kind}${known}`)), late(), disk()];
  } else if (scope === 'rack' && a.racks?.state === 'ok') {
    const sent = last(a.crossing?.sent);
    items = [
      tile('part', rackShare === null ? null : share(rackShare), t('through.top.rackPart', { p: expected === undefined ? DASH : share(expected) }), {
        niveau: rackShare !== null && expected && rackShare >= 2 * expected ? 'warn' : undefined,
      }),
      moved('written'),
      tile('copies', sent === null ? null : a.crossing!.sent_partial || minimum(a.crossing!, a.crossing!.sent) ? t('through.atLeast', { v: perSecond(sent) }) : perSecond(sent), t('through.top.copies')),
      tile('broker', part === null ? null : share(part), // A sum of 0 is nothing written only when every broker is known.
        biggest ? t('through.top.oneBroker', { id: biggest.id }) : t(brokers.length && brokers.every((b) => last(b.written) === 0) ? 'through.top.noBroker' : 'through.top.anyBroker')),
    ];
  } else items = [moved('written'), moved('read'), broker(), late(), disk()];

  return { verdict, health, items };
}
