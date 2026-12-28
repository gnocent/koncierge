// What the Before and after screen answers: the pill, the sentence, the figures and « Que faire ? ». Pure: the words and the formats are given.
// The first case that applies wins. A source that did not answer never reads as « nothing changed ».
import type { Verdict } from '../../components/frame/Indicators.svelte';
import type { BrokerLot, TopologyDiff } from '../../lib/api';
import { changes, CROWD, emptied, model, neighbourMean, type Emptied } from './model.ts';

export interface Words {
  /** A key of `comparep.`; with `n`, its plural forms. */
  say: (key: string, params?: Record<string, string | number>, n?: number) => string;
  num: (v: number) => string;
  /** A date of the past, as said in a sentence. */
  when: (ms: number) => string;
}

export interface Facts {
  /** The first date does not precede the second. */
  order: boolean;
  /** The history holds no reading at one of the dates. */
  noData: boolean;
  /** The day of the first reading kept, said, when the first date is before it. */
  since?: { day: string } | { time: string };
  /** The reading did not answer. */
  failed: boolean;
  diff: TopologyDiff | null;
  /** A date asked that holds no reading close enough: nothing is compared. */
  far?: { asked: number; at: number } | null;
  /** The second date is in the past: no gesture follows from it. */
  past?: boolean;
  /** The brokers against their peers, at the second date; null: not read. */
  lot: BrokerLot | null;
}

export type FigureId = 'left' | 'joined' | 'replicas' | 'leaders' | 'isrs' | 'topics' | 'groups' | 'held' | 'offline' | 'underMin' | 'changes' | 'settings';

export interface Figure {
  id: FigureId;
  value: string;
  label: string;
  level?: 'ok' | 'warn' | 'bad';
}

export interface Advice {
  texte: string;
  texteTestid: string;
  /** The screen that does what is advised. */
  to?: 'moves';
  /** The machine the advice speaks of: its sheet opens. */
  machine?: string;
  /** The broker or the machine the sentence cites. */
  names?: string[];
}

export interface Answer {
  pill: { niveau: 'ok' | 'warn' | 'bad' | 'mute'; court: string; texte: string };
  /** Null: there is no line of figures (nothing was compared). */
  head: Verdict | null;
  figures: Figure[];
  advice: Advice[];
}

const NAMED = 3;

export function answer(f: Facts, w: Words): Answer {
  const { say, num } = w;
  const key = (k: string) => `comparep.${k}`;
  const none = (court: string, texte: string, advice: Advice[] = []): Answer => ({ pill: { niveau: 'mute', court, texte }, head: null, figures: [], advice });
  const tip = (id: string, k: string, params: Record<string, string | number> = {}, n?: number): Advice => ({
    texte: say(key(k), params, n),
    texteTestid: `compare-advice-${id}`,
    ...(params.host !== undefined ? { names: [String(params.host)] } : params.id !== undefined ? { names: [`broker ${params.id}`, `Broker ${params.id}`] } : {}),
  });
  if (f.order) return none(say(key('pill.order')), say(key('order')), [tip('order', 'advice.order')]);
  if (f.noData) return none(say(key('pill.noData')), say(key('noData')), [f.since ? tip('nocapture', 'time' in f.since ? 'advice.noDataSince.today' : 'advice.noDataSince', { ...f.since }) : tip('nocapture', 'advice.noData')]);
  if (f.failed) return none(say(key('pill.failed')), say(key('failed')));
  if (f.far) return none(say(key('pill.noData')), say(key('far'), { asked: w.when(f.far.asked), at: w.when(f.far.at) }));
  const d = f.diff;
  if (!d) return none('', '');

  const count = changes(d);
  const counted = say(key('pill.changes'), { n: num(count) }, count);
  const fig = (id: FigureId, n: number, level?: Figure['level']): Figure => ({ id, value: num(n), label: say(key(`fig.${id}`), {}, n), level });
  const topics = d.topics_created.total + d.topics_deleted.total + d.topic_configs.total + d.topic_partitions.total;
  const groups = d.groups_created.total + d.groups_deleted.total + d.group_states.total;
  const plain = (
    [
      ['left', d.brokers_left.total],
      ['joined', d.brokers_joined.total],
      ['replicas', d.replicas],
      ['leaders', d.leaders],
      ['isrs', d.isrs],
      ['topics', topics],
      ['groups', groups],
    ] as const
  )
    .filter(([, n]) => n > 0)
    .map(([id, n]) => fig(id, n));
  const all = d.figures.length > CROWD ? crowdFigures(d, w, count) : plain;
  const done = (niveau: 'ok' | 'warn' | 'bad' | 'mute' | 'note', court: string, name: string, texte: string, figures = all, advice: Advice[] = [tip('none', 'advice.nothing')]): Answer => {
    // A sentence: « broker 11 … » takes a capital, a name of the cluster stays as it is.
    const nom = /^(les )?brokers? /.test(name) ? name[0].toUpperCase() + name.slice(1) : name;
    return {
      pill: { niveau: niveau === 'note' ? 'mute' : niveau, court, texte: [nom, texte].filter(Boolean).join(' : ') },
      head: { niveau, nom, texte },
      figures,
      advice: f.past ? [] : advice,
    };
  };

  const mute = d.figures.filter((b) => b.stale_since !== undefined);
  const left = d.brokers_left.items ?? [];
  const at = (id: number) => d.figures.find((b) => b.id === id)?.left_ms;
  // Starting a broker again is only worth it while partitions still name it; one emptied before it left is said so.
  const carried = new Set((d.losses ?? []).filter((l) => l.replicas > 0).map((l) => l.id));
  const still = new Map((d.losses ?? []).map((l) => [l.id, l.held_now]));
  const gone = f.past
    ? []
    : left
        .flatMap((b) => (still.get(b.id) ? [tip(`left-${b.id}`, 'advice.restart', { id: b.id })] : carried.has(b.id) ? [tip(`bare-${b.id}`, 'advice.bare', { id: b.id })] : []))
        .slice(0, NAMED);
  if (mute.length) {
    const ids = mute.map((b) => b.id).join(', ');
    const since = Math.min(...mute.map((b) => b.values_at ?? b.stale_since!));
    const nom = say(key('mute'), { ids }, mute.length);
    return done('mute', say(key('pill.mute')), nom, say(key('mute.text'), { at: w.when(since) }), all, [tip('mute', 'advice.mute', { ids }, mute.length), ...gone]);
  }

  if (d.brokers_left.total) {
    const n = d.brokers_left.total;
    const losses = d.losses ?? [];
    const sum = (k: 'replicas' | 'leaders' | 'offline' | 'under_min') => losses.reduce((a, l) => a + l[k], 0);
    const [one] = left;
    const empty = !carried.size;
    const when = n === 1 && !empty ? at(one.id) : undefined;
    const nom = n > 1 ? say(key('gone.many'), { n: num(n) }, n) : say(key(when === undefined ? 'gone.one' : 'gone.at'), { id: one.id, at: when === undefined ? '' : w.when(when) });
    // With several brokers gone a partition is in the list of each: the counts of partitions are only given for one.
    const offline = sum('offline');
    const texte = empty
      ? say(key('gone.empty'), {}, n)
      : offline
      ? n === 1
        ? say(key('gone.offline'), { n: num(offline) }, offline)
        : say(key('gone.offlineSome'))
      : say(key('gone.leaders'), { n: num(sum('leaders')) }, sum('leaders'));
    // Emptied before it left, with every partition served: something to know, not a fault.
    const calm = !empty && losses.every((l) => l.held_now === 0 && !l.offline && !l.under_min);
    const figures = [
      fig('left', n, empty ? 'warn' : calm ? undefined : 'bad'),
      ...(n === 1 ? [fig('offline', offline, offline ? 'bad' : 'ok')] : []),
      ...(n === 1 && sum('under_min') ? [fig('underMin', sum('under_min'), 'bad')] : []),
      fig('held', sum('replicas')),
      ...(d.leaders ? [fig('leaders', d.leaders)] : []),
    ];
    return done(empty ? 'warn' : calm ? 'note' : 'bad', say(key(empty || calm ? 'pill.left' : 'pill.gone'), { n: num(n) }, n), nom, texte, figures, gone);
  }

  const bare = emptied(d);
  if (bare.length) {
    const [one] = bare;
    const nom = bare.length > 1 ? say(key('emptied.many'), { n: num(bare.length) }, bare.length) : say(key('emptied.one'), { id: one.id });
    const texte =
      bare.length > 1
        ? say(key('emptied.ids'), { ids: bare.map((b) => b.id).join(', ') })
        : say(key(one.to === null ? 'emptied.spread' : 'emptied.to'), { n: num(one.replicas), to: one.to ?? '' }, one.replicas);
    const odd = outOfLot(bare, f.lot);
    const advice: Advice[] = odd.length ? [{ ...tip('rebalance', 'advice.rebalance', { ids: odd.join(', ') }, odd.length), to: 'moves' }] : [tip('none', 'advice.nothing')];
    return done('note', counted, nom, texte, all, advice);
  }

  if (d.brokers_joined.total) {
    const n = d.brokers_joined.total;
    const [one] = d.brokers_joined.items ?? [];
    const held = d.figures.find((b) => b.id === one.id)?.is;
    // In a crowd the drawing has a line a machine: one that came whole is named.
    const its = d.figures.filter((b) => b.host === one.host);
    if (d.figures.length > CROWD && n > 1 && its.length === n && its.every((b) => !b.was && b.is)) {
      const r = its.reduce((a, b) => a + b.is!.replicas, 0);
      const mean = neighbourMean(model(d), one.host);
      // Far: under half of what the other machines of its rack hold on average.
      const said = !r ? 'advice.machineEmpty' : mean !== null && r < mean / 2 ? 'advice.machineFar' : 'advice.machine';
      const advice = [{ ...tip('none', said, { host: one.host }), machine: one.host }];
      return done('note', counted, say(key('joined.machine'), { host: one.host }), say(key('joined.machineHolds'), { brokers: num(n), n: num(r) }, r), all, advice);
    }
    const nom = n > 1 ? say(key('joined.many'), { n: num(n) }, n) : say(key('joined.one'), { id: one.id });
    const texte = n === 1 && held ? say(key('joined.holds'), { n: num(held.replicas) }, held.replicas) : counted;
    return done('note', counted, nom, texte);
  }

  if (!count) {
    return done('ok', say(key('pill.same')), say(key('same')), say(key('same.text')), [], [tip('same', 'advice.same')]);
  }

  const created = d.topics_created.total;
  const deleted = d.topics_deleted.total;
  if (count === created + deleted) {
    const nom = [created ? say(key('created'), { n: num(created) }, created) : '', deleted ? say(key('deleted'), { n: num(deleted) }, deleted) : ''].filter(Boolean).join(', ');
    return done('note', counted, nom, say(key('topicsOnly')));
  }
  return done('note', counted, counted, say(key('changed.text')));
}

/** In a crowd the drawing already says the brokers and the leaders: the figures tell how much changed, and what is outside the brokers. */
function crowdFigures(d: TopologyDiff, { say, num }: Words, count: number): Figure[] {
  const out: Figure[] = [{ id: 'changes', value: say('comparep.fig.changesValue', { n: num(count) }, count), label: say('comparep.fig.changes') }];
  const add = (id: FigureId, n: number, value: string, label: string) => n > 0 && out.push({ id, value, label });
  add('replicas', d.replicas, num(d.replicas), say('comparep.fig.replicas', {}, d.replicas));
  const [made, dropped] = [d.topics_created.total, d.topics_deleted.total];
  add('topics', made + dropped, [made ? `+${num(made)}` : '', dropped ? `−${num(dropped)}` : ''].filter(Boolean).join(' '), say('comparep.fig.topicsMoved', {}, made + dropped));
  const set = d.topic_configs.total;
  add('settings', set, say('comparep.fig.settingsValue', { n: num(set) }, set), say('comparep.fig.settings'));
  const groups = d.groups_created.total + d.groups_deleted.total + d.group_states.total;
  // « Emptied » is only said when every change of a group, all of them listed, is that one.
  const emptiedAll = (d.group_states.items ?? []).filter((g) => g.to === 'Empty').length === groups;
  add('groups', groups, num(groups), say(emptiedAll ? 'comparep.fig.groupsEmptied' : 'comparep.fig.groups', {}, groups));
  add('topics', d.topic_partitions.total, num(d.topic_partitions.total), say('comparep.fig.bigger', {}, d.topic_partitions.total));
  add('isrs', d.isrs, num(d.isrs), say('comparep.fig.isrs', {}, d.isrs));
  return out.filter((f, i) => out.findIndex((o) => o.id === f.id) === i);
}

/** The brokers of the racks of the emptied ones that the comparison of the brokers calls empty or out of the lot: without one, no rebalancing is advised. */
function outOfLot(bare: Emptied[], lot: BrokerLot | null): number[] {
  const racks = new Set(bare.map((b) => b.rack));
  return (lot?.brokers ?? []).filter((b) => racks.has(b.rack) && !b.drained_at && (b.state === 'empty' || Object.values(b.cells).some((c) => c.out))).map((b) => b.id);
}
