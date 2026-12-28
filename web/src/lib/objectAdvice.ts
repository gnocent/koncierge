// The pill of a topic, a broker, a machine or a rack and its « Que faire ? »: what the server judged (`state`, `advice`) turned into
// sentences with their link or gesture, the same on every tab. Pure: the words come from `tr`, so that no catalogue and no page is loaded.
import type { Judged, ObjectKind, ObjectState, ServedAdvice } from './api/advice.ts';
import { bytes, duration, pct } from './format.ts';
import { fullDay } from './fullDay.ts';
import type { Etat } from './frame.svelte';
import type { AdviceOpts } from './groupAdvice.ts';
import type { Key, PluralKey } from './i18n';
import { stateKey, type TopicStateCode } from './topicState.ts';

type Conseil = NonNullable<Etat['conseils']>[number];
type Tr = AdviceOpts['tr'];

/** Where a piece of advice leads. */
export type AdviceTarget =
  | { to: 'brokers' }
  | { to: 'broker'; broker: number }
  | { to: 'config'; topic?: string }
  | { to: 'topic'; topic: string }
  | { to: 'replicas'; broker: number }
  | { to: 'group'; group: string }
  | { to: 'map' }
  | { to: 'members'; group: string }
  | { to: 'connector'; connect: string; connector: string }
  | { to: 'team'; team: string }
  | { to: 'partitions'; partitions: number[] };

/** A gesture a piece of advice prepares. */
export type AdviceGesture =
  /** `partitions` is absent for the leaders of a broker or of a place. */
  | { do: 'elect'; partitions?: number[] }
  | { do: 'rebalance'; partitions: number[] }
  | { do: 'move'; topic: string; partition: number; from: number; to: number }
  | { do: 'give'; broker: number; from: number };

export interface ObjectOpts {
  /** The address of a target; undefined gives no link: the tab on screen is not led to. */
  href: (to: AdviceTarget) => string | undefined;
  /** What runs a gesture; absent when nothing can be written. */
  gesture?: (g: AdviceGesture) => (() => void) | undefined;
  /** The lines of the tab on screen, after the common advice. */
  own?: Conseil[];
  /** What the reading says of itself (silent source, first reading), before the advice. */
  notices?: Conseil[];
  tr: Tr;
  /** The date of the reading; the clock when absent. */
  now?: number;
}

/** Past this many, partitions are counted instead of named. */
const NAMED = 3;

const list = (words: string[], tr: Tr) => new Intl.ListFormat(tr.lang === 'fr' ? 'fr' : 'en-GB').format(words);

function word(kind: ObjectKind, code: string, tr: Tr): string {
  return tr.t(kind === 'topic' && code !== 'abandoned' ? stateKey(code as TopicStateCode) : (`oadv.state.${code}` as Key));
}

/** The sentence of one piece of advice with its link or gesture; none for a code that has no words here. */
function conseil(a: ServedAdvice, kind: ObjectKind, { href, gesture, tr, now }: ObjectOpts): Conseil {
  const named = (l: number[]) => (l.length > NAMED ? tr.tn('tparts.top.partitions', l.length) : list([...l].sort((x, y) => x - y).map((p) => `p${p}`), tr));
  const brokers = (ids: number[]) =>
    ids.length === 1 ? tr.t('tparts.top.broker', { id: ids[0] })
    : ids.length > NAMED ? tr.tn('tparts.top.brokers', ids.length)
    : tr.t('tparts.top.brokerList', { ids: list(ids.map(String), tr) });
  const say = (texte: string, gras: string[] = [], to?: AdviceTarget, lien?: Key, vars?: Record<string, string>): Conseil => {
    const address = to && href(to);
    return { texte, texteTestid: `advice-${a.code}`, ...(gras.length ? { gras } : {}), ...(address && lien ? { href: address, lien: tr.t(lien, vars) } : {}) };
  };
  const members = (group: string): [AdviceTarget, Key] => [{ to: 'members', group }, 'oadv.link.members'];
  const connector = (connect: string, name: string): [AdviceTarget, Key] => [{ to: 'connector', connect, connector: name }, 'oadv.link.connector'];
  const act = (c: Conseil, g: AdviceGesture, label: string, more: { testid?: string } = {}): Conseil => {
    const run = gesture?.(g);
    return run ? { ...c, action: { texte: label, run }, ...more } : c;
  };

  const alone = kind === 'broker';
  const one = (id: number) => tr.t('oadv.broker', { id });
  const quiet = (q: boolean | undefined, texte: string) => (q ? `${tr.t('oadv.quiet')} ${texte}` : texte);

  switch (a.code) {
    case 'offline': {
      const who = brokers(a.brokers);
      const names = named(a.partitions);
      const vars = { brokers: who, names };
      const texte = a.safe
        ? tr.t(a.brokers.length === 1 ? 'tparts.advice.safe.one' : 'tparts.advice.safe.other', vars)
        : tr.tn('tparts.advice.offline', a.partitions.length, vars);
      return { ...say(texte, [who, names], { to: 'brokers' }, 'oadv.link.brokers'), texteTestid: 'topic-leaderless' };
    }
    case 'under_min_isr': {
      const who = a.brokers?.length ? brokers(a.brokers) : '';
      const texte = tr.tn(who ? 'oadv.under_min_isr' : 'oadv.under_min_isr.add', a.partitions.length, { brokers: who });
      return say(texte, who ? [who] : [], { to: 'brokers' }, 'oadv.link.brokers');
    }
    case 'extend_retention': {
      const dated = a.age_ms !== undefined && a.kept_ms !== undefined;
      const texte = dated
        ? tr.t('oadv.extend_retention', { group: a.group, age: duration(a.age_ms!), kept: duration(a.kept_ms!) })
        : tr.t('oadv.extend_retention.soon', { group: a.group });
      return say(texte, [a.group], { to: 'config' }, 'oadv.link.config');
    }
    case 'restart_reader': {
      // A group that commits by hand may still run: its deletion is never advised.
      const texte = a.unsure
        ? a.since === undefined
          ? tr.t('oadv.restart_reader.unsureUndated', { group: a.group })
          : tr.t('oadv.restart_reader.unsure', { group: a.group, since: tr.since(a.since) })
        : tr.t(a.erased ? 'oadv.restart_reader.erased' : 'oadv.restart_reader', { group: a.group });
      return say(texte, [a.group], ...members(a.group));
    }
    case 'reader_stopped': {
      const since = a.since === undefined ? undefined : tr.since(a.since);
      // A group that commits by hand may still run: its deletion is never advised.
      const key = a.unsure ? (since ? 'oadv.restart_reader.unsure' : 'oadv.restart_reader.unsureUndated') : since ? 'oadv.reader_stopped' : 'oadv.reader_stopped.undated';
      const texte = tr.t(key, { group: a.group, since: since ?? '' }) + (a.n ? ` ${tr.tn('oadv.reader_stopped.others', a.n)}` : '');
      return say(texte, [a.group], ...(a.connector && a.connect ? connector(a.connect, a.connector) : members(a.group)));
    }
    case 'repair_connector': {
      const texte = a.since === undefined
        ? tr.t('oadv.repair_connector.undated', { connector: a.connector })
        : tr.t('oadv.repair_connector', { connector: a.connector, since: tr.since(a.since) });
      return say(texte, [a.connector], ...connector(a.connect, a.connector));
    }
    case 'add_members': {
      const variant = a.need === undefined || a.need <= a.members ? '.full' : a.capped ? '.capped' : '';
      // `range` cuts each topic on its own: what bounds the members is the widest topic, not the sum of the partitions.
      const widest = a.by === 'widest_topic' && variant && !a.connector ? '.widest' : '';
      const key = `oadv.add_members${a.connector ? '.tasks' : ''}${widest}${variant}` as Key;
      const values = { group: a.group, members: tr.num(a.members), need: tr.num(a.need ?? a.members) };
      const texte = widest ? tr.tn(key as Parameters<typeof tr.tn>[0], a.cap ?? 0, values) : tr.t(key, values);
      return say(texte, [a.group], ...(a.connector && a.connect ? connector(a.connect, a.connector) : members(a.group)));
    }
    case 'look_members':
      return say(tr.t(`oadv.look_members${a.pace ? `.${a.pace}` : ''}` as Key, { group: a.group }), [a.group], ...members(a.group));
    case 'look_machine': {
      const what = a.share === undefined ? '.quiet' : Math.abs(a.share - 0.5) < 0.05 ? '.half' : '';
      const who = a.connector ?? a.group;
      const key = `oadv.look_machine${a.connector ? '.tasks' : ''}${what}` as Key;
      const texte = tr.t(key, { group: who, host: a.host, percent: Math.round(100 * (a.share ?? 0)) });
      return say(texte, [a.host, who], ...members(a.group));
    }
    case 'under_replicated': {
      const who = brokers(a.brokers);
      const alone = a.brokers.length === 1;
      const texte = tr.tn(alone ? 'tparts.advice.behindOne' : 'tparts.advice.behindMany', a.copies, { brokers: who });
      return alone
        ? say(texte, [who], { to: 'broker', broker: a.brokers[0] }, 'oadv.link.broker')
        : say(texte, [who], { to: 'brokers' }, 'oadv.link.brokers');
    }
    case 'watch': {
      if (a.silent || !a.group) return say(tr.t('oadv.watch.silent'));
      const texte = a.age_ms === undefined ? tr.t('oadv.watch.undated', { group: a.group }) : tr.t('oadv.watch', { group: a.group, age: duration(a.age_ms) });
      return say(texte, [a.group], ...members(a.group));
    }
    case 'no_reader': {
      const texte = tr.t(a.compacted ? 'oadv.no_reader.compacted' : 'oadv.no_reader');
      const frees = a.bytes === undefined ? '' : ` ${tr.t('oadv.no_reader.frees', { size: bytes(a.bytes) })}`;
      return a.team ? say(texte + frees, [], { to: 'team', team: a.team }, 'oadv.link.team', { team: a.team }) : say(texte + frees);
    }
    case 'rack_rule': {
      const names = named(a.partitions);
      return act(say(tr.t('tparts.advice.rule', { names }), [names]), { do: 'rebalance', partitions: a.partitions }, tr.t('tparts.advice.rebalance'));
    }
    case 'heavy': {
      const names = named(a.partitions);
      const texte = tr.tn('oadv.heavy', a.partitions.length, { names, share: pct(a.share * 100) });
      return say(texte, [names], { to: 'partitions', partitions: a.partitions }, 'oadv.link.partitions');
    }
    case 'leaders_away': {
      if (!a.partitions) {
        const n = a.n ?? 0;
        const leaders = tr.tn('oadv.leaders', n);
        const c = say(tr.tn('oadv.leaders_away.counted', n, { leaders }), [leaders]);
        return act(c, { do: 'elect' }, tr.tn('tparts.advice.elect' as PluralKey, n), { testid: 'issue-leaders-link' });
      }
      const n = a.partitions.length;
      const names = named(a.partitions);
      const leaders = tr.tn('oadv.leaders', n);
      const c = say(tr.tn('oadv.leaders_away', n, { names, leaders }), [n === 1 ? names : leaders]);
      return act(c, { do: 'elect', partitions: a.partitions }, tr.tn('tparts.advice.elect' as PluralKey, n), { testid: 'dist-elect' });
    }
    case 'restart': {
      let texte: string;
      if (alone) texte = tr.t('hbroker.todo.lost', { host: a.host ?? '' });
      else if (a.all) texte = tr.t('pb.place.do.start', { what: tr.t(kind === 'rack' ? 'pb.place.itsMachines' : 'pb.place.theMachine') });
      else texte = tr.tn('pb.place.do.restart', a.brokers.length, { ids: list(a.brokers.map(String), tr) });
      const c = a.brokers.length === 1 ? say(texte, a.host ? [a.host] : [], { to: 'broker', broker: a.brokers[0] }, 'oadv.link.broker') : say(texte);
      return alone ? { ...c, texteTestid: 'broker-lost' } : c;
    }
    case 'network':
      return { ...say(tr.t('oadv.network')), texteTestid: 'broker-fenced' };
    case 'late_copies': {
      if (a.from === undefined) return say(tr.t(`oadv.late_copies.here.${kind}` as Key));
      const who = one(a.from);
      return say(tr.t('oadv.late_copies', { broker: who }), [who], { to: 'broker', broker: a.from }, 'oadv.link.broker');
    }
    case 'check_host': {
      const host = alone && a.port !== undefined ? `${a.host}:${a.port}` : a.host;
      const vars = { host, id: a.broker, since: a.since === undefined ? '' : tr.since(a.since) };
      const start = tr.t(`oadv.check_host${alone ? '' : '.place'}${a.since === undefined ? '.undated' : ''}` as Key, vars);
      const rest = a.out_of_isr ? tr.tn('oadv.check_host.late', a.out_of_isr) : tr.t('oadv.check_host.others');
      const c = say(`${start} ${rest}`, [host]);
      return alone ? { ...c, texteTestid: 'broker-mute-banner' } : c;
    }
    case 'only_copy':
    case 'read_only':
    case 'quorum': {
      const stop = a.wait === undefined ? tr.t('oadv.stop.no') : tr.t('oadv.stop.wait', { broker: one(a.wait), rack: a.rack ?? '' });
      if (a.code !== 'only_copy') return say(`${stop} ${a.code === 'quorum' ? tr.t('oadv.quorum') : tr.tn('oadv.read_only', a.n ?? 0)}`);
      const on = a.alone ? `oadv.only_copy.${kind === 'rack' ? 'rack' : 'machine'}` : 'oadv.only_copy.isr';
      return say(`${stop} ${tr.tn(on as PluralKey, a.n, { topic: a.topic })}`, [a.topic], { to: 'topic', topic: a.topic }, 'oadv.link.topic');
    }
    case 'restart_group': {
      const since = a.since ? tr.since(a.since) : undefined;
      const key = a.unsure ? 'oadv.restart_reader.unsure' : 'oadv.restart_group';
      const undated = a.unsure ? 'oadv.restart_reader.unsureUndated' : 'oadv.restart_group.undated';
      const texte = tr.t(since ? key : undated, { group: a.group, since: since ?? '' });
      return say(texte, [a.group], { to: 'group', group: a.group }, 'oadv.link.connector');
    }
    case 'cut_retention': {
      // After a reader has to start again, the retention is shortened only then.
      const then = a.after ? '.then' : '';
      const who = a.broker === undefined ? '' : one(a.broker);
      const kept = a.share === undefined ? ''
        : alone ? `, ${tr.t('oadv.cut.kept', { share: pct(a.share * 100) })}`
        : `, ${tr.t('oadv.cut.keptBy', { share: pct(a.share * 100), broker: who })}`;
      const day = fullDay(a.full_at, now);
      const full = day ? ` : ${tr.t(`oadv.cut.full${then}` as Key, { day })}` : '.';
      const texte = tr.t(`oadv.cut${then}` as Key, { topic: a.topic }) + kept + (tr.lang === 'fr' ? full : full.replace(' :', ':')) + (a.after ? ` ${tr.t('oadv.cut.before')}` : '');
      const c = say(texte, [a.topic, ...(alone || !who ? [] : [who])], { to: 'config', topic: a.topic }, 'oadv.link.config');
      return !a.after && a.min_ms && a.group && a.age_ms !== undefined ? { ...c, bulle: tr.t('oadv.cut.floor', { least: duration(a.min_ms), group: a.group, age: duration(a.age_ms) }) } : c;
    }
    case 'free_disk':
      return say(tr.t('pb.place.do.free', { id: a.broker }), [], { to: 'replicas', broker: a.broker }, 'oadv.link.replicas');
    case 'issue':
      return say(a.remedy ? tr.t(`remedy.${a.remedy}` as Key) : tr.t('oadv.issue'), [], { to: 'map' }, 'oadv.link.map');
    case 'give_leaders': {
      const who = one(a.broker);
      const texte = tr.tn(`oadv.give_leaders.${a.to}` as PluralKey, a.leaders, { broker: who, topic: a.topic });
      return say(quiet(a.quiet, texte), [who, a.topic]);
    }
    case 'move': {
      const to = one(a.to);
      const from = one(a.from);
      const vars = { partition: a.partition, topic: a.topic, to, from };
      const c = say(quiet(a.quiet, tr.t(alone ? 'oadv.move' : 'oadv.move.place', vars)), alone ? [a.topic] : [from, a.topic]);
      return act(c, { do: 'move', topic: a.topic, partition: a.partition, from: a.from, to: a.to }, tr.t('oadv.prepare'));
    }
    case 'give_replicas': {
      const who = one(a.from);
      const taker = one(a.broker);
      const said = tr.t(alone ? 'oadv.give_replicas' : 'oadv.give_replicas.place', { taker, broker: who, n: tr.num(a.replicas) });
      const c = say(alone ? said : quiet(a.quiet, said), alone ? [who] : [taker, who]);
      return act(c, { do: 'give', broker: a.broker, from: a.from }, tr.t('oadv.prepare'));
    }
  }
}

/** The reasons not to stop a place, the gravest first. */
const STOPS = ['only_copy', 'quorum', 'read_only'];
type Stop = Extract<ServedAdvice, { code: 'only_copy' | 'read_only' | 'quorum' }>;

/** The sentences of the advice; two reasons not to stop are one sentence, so that « do not stop it » is said once. */
function sentences(advice: ServedAdvice[], kind: ObjectKind, opts: ObjectOpts): Conseil[] {
  const stops = advice.filter((a): a is Stop => STOPS.includes(a.code)).sort((a, b) => STOPS.indexOf(a.code) - STOPS.indexOf(b.code));
  if (stops.length !== 2) return advice.flatMap((a) => conseil(a, kind, opts) ?? []);
  const { tr } = opts;
  const [a, b] = stops;
  // The quorum has no broker to wait for: the other reason says it.
  const first = conseil({ ...a, wait: a.wait ?? b.wait, rack: a.rack ?? b.rack }, kind, opts)!;
  const said = first.texte.replace(/\.$/, '');
  const texte =
    b.code !== 'read_only' ? tr.t('oadv.stop.then', { first: said, rest: tr.t('oadv.quorum') })
    : tr.tn(a.code === 'quorum' ? 'oadv.stop.andReadOnly' : 'oadv.stop.others', b.n ?? 0, { first: said });
  return [{ ...first, texte }, ...advice.filter((x) => !STOPS.includes(x.code)).flatMap((x) => conseil(x, kind, opts) ?? [])];
}

/** What is written when there is nothing to do, as the server says which (`calm`). */
function calm(kind: ObjectKind, state: ObjectState, tr: Tr): Conseil | undefined {
  const code = state.calm;
  if (code === undefined) return undefined;
  if (kind === 'topic') return { texte: tr.t(code === 'usual' ? 'oadv.calm.usual' : 'oadv.calm.none'), texteTestid: 'topic-advice-none' };
  const n = state.n ?? 0;
  const texte =
    code === 'drained' ? tr.t('oadv.calm.drained')
    : code === 'alike' ? tr.t('hbroker.todo.writesAlike')
    : code === 'idle' ? tr.t('hbroker.todo.calm')
    : code === 'cpu_unknown' ? `${tr.t('oadv.calm.measured')} ${tr.t(state.no_agent ? 'oadv.calm.noAgent' : 'oadv.calm.cpuUnread')}`
    : code === 'can_stop' ? tr.t(kind === 'rack' ? 'oadv.calm.stop.rack' : 'oadv.calm.stop.machine')
    : code === 'no_more' ? tr.tn('pb.place.do.noMore', n)
    : code !== 'unknown_stop' ? undefined
    : n ? tr.tn(`pb.place.do.unread.${kind}` as PluralKey, n)
    : tr.t('pb.place.do.unknown');
  return texte === undefined ? undefined : { texte, texteTestid: 'advice-calm' };
}

/** The banners of a reading (their `data-testid`) that a piece of advice says in full. */
const SAID_BY: Partial<Record<ServedAdvice['code'], string[]>> = { network: ['broker-fenced'], restart: ['broker-lost'], check_host: ['broker-mute-banner', 'broker-stale'] };

/** The reading notices that no advice already says. */
export const unsaidBy = (notices: Conseil[], advice: ServedAdvice[] | undefined): Conseil[] =>
  notices.filter((c) => !(advice ?? []).some((a) => SAID_BY[a.code]?.includes(c.texteTestid ?? '')));

/** « Elect the leaders », known from the problems, is added only beside a judged advice that does not say it. */
export function electionDue(advice: ServedAdvice[] | undefined): boolean {
  return advice !== undefined && !advice.some((a) => a.code === 'leaders_away');
}

/** The state of an object for `<Screen etat>`. Advice that is absent is not judged: « nothing to do » is then never written. */
export function objectEtat(served: Judged, kind: ObjectKind, opts: ObjectOpts): Etat {
  const { own = [], notices = [], tr } = opts;
  const { state, advice } = served;
  // A code newer than this page has no words: it is left out.
  // An identifier names one line of the page: a second sentence about partitions without a leader takes its own.
  let named = false;
  const said = sentences(advice ?? [], kind, opts).map((c) => {
    if (c.texteTestid !== 'topic-leaderless') return c;
    if (named) return { ...c, texteTestid: 'topic-leaderless-more' };
    named = true;
    return c;
  });
  // Returns of leaders are not something wrong: « nothing to do » stands before them. It does not stand above a reading notice or a gesture of the tab.
  const quiet = advice?.every((a) => a.code === 'leaders_away') && !notices.length && !own.some((c) => c.action || c.href);
  const nothing = quiet && state ? calm(kind, state, tr) : undefined;
  const conseils = [...notices, ...(nothing ? [nothing] : []), ...said, ...own];
  // Without a line, the panel would say « nothing to do » of a good state: not when nothing was judged, or could not be said.
  const unsaid = !conseils.length && (advice === undefined || advice.length > 0);
  return {
    niveau: state?.level ?? 'mute',
    texte: state ? word(kind, state.code, tr) : tr.t('oadv.state.unmeasured'),
    conseils,
    ...(unsaid ? { rien: tr.t('oadv.unjudged') } : {}),
  };
}
