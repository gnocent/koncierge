// The answer and the figures at the head of the History tab: the first case that applies. Pure: the words are given, no Svelte, no DOM, no
// clock. A figure that is not known is a dash with its reason, never 0; a count that is only a least is said so.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { GroupDetail } from '../../../lib/api/groups';
import type { GroupModel } from '../../../lib/groupModel.ts';
import { lagTone } from '../../../lib/level.ts';
import { about, count, DASH, date, fine, hour, per, span, stretch, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { HistoryFacts, Rung } from './facts.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

const DAY = 86_400;
/** The longest name of an alert that a narrow figure holds before its hour. */
const NAME = 18;

type Said = { verdict: Verdict; items: TopItem[] };

export function topline({ model, facts, group, narrow, words, pending = false }: { /** The grids are not there: nothing is said of the past. */ pending?: boolean; model: GroupModel; facts: HistoryFacts; group: GroupDetail; narrow: boolean; words: Words }): Said {
  const { t, tn } = words;
  const { now } = model;
  const { story, moment, commits } = facts;
  const members = group.group?.members ?? [];

  const sameDay = (s: number) => when(s, now) === hour(s);
  const at = (s: number) => (sameDay(s) ? t('ghistoryTab.top.at', { time: hour(s) }) : t('ghistoryTab.top.atDay', { date: date(s), time: hour(s) }));
  const least = (v: string) => (story.atLeast ? t('ghistoryTab.top.atLeast', { n: v }) : v);
  const counted = (key: Parameters<typeof tn>[0], n: number, vars: Record<string, string | number> = {}) => tn(key, n, { ...vars, count: least(count(n)) });
  const period = about(now - facts.since);

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `group-history-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: more.bulle ?? t('ghistoryTab.top.unmeasured'), niveau: undefined } : {}),
  });

  const rung = (): TopItem => {
    if (facts.unread) return tile('alerts', null, t('ghistoryTab.top.chronicleUnread'));
    const own = facts.rung;
    const ringing = own.filter((r) => r.until === null);
    if (own.length) {
      const l: Rung[] = ringing.length ? ringing : own;
      // Where the line is narrow, a long name leaves the figure for its bubble.
      const bare = l.length > 1 || (narrow && l[0].name.length > NAME);
      const label = !ringing.length
        ? t('ghistoryTab.top.alertOver', { name: l[l.length - 1].name, at: at(l[l.length - 1].since) })
        : bare ? t('ghistoryTab.top.since', { time: when(Math.min(...l.map((r) => r.since)), now) }) : t('ghistoryTab.top.alertOne', { name: l[0].name, time: when(l[0].since, now) });
      return tile('alerts', tn('ghistoryTab.top.alerts', own.length), label, { niveau: ringing.length ? 'bad' : undefined, bulle: [...new Set(l.map((r) => r.long ?? r.name))].join(', ') });
    }
    const near = facts.near;
    const label = !near.length ? t('ghistoryTab.top.noRule') : tn('ghistoryTab.top.others', near.length, near.length === 1 ? { kind: near[0].on!.kind, name: near[0].on!.name } : {});
    return tile('alerts', tn('ghistoryTab.top.alerts', 0), label);
  };
  const ago = (s: number) => (now - s >= DAY ? t('ghistoryTab.top.atDay', { date: date(s), time: hour(s) }) : now - s < 5 ? t('ghistoryTab.top.justNow') : t('ghistoryTab.top.ago', { v: span(now - s) }));
  const pace = (): TopItem => {
    // Without the rate, the figure is a dash: the words say of what the last one is.
    const label = commits.last === null ? t('ghistoryTab.top.lastUnknown') : t(commits.now === null ? 'ghistoryTab.top.lastOnly' : 'ghistoryTab.top.last', { when: ago(commits.last) });
    if (commits.now === null) return tile('commits', null, label, commits.why ? { bulle: t(commits.why as Parameters<typeof t>[0]) } : {});
    return tile('commits', tn('ghistoryTab.top.commits', Math.round(commits.now)), label, { unite: t(narrow ? 'ghistoryTab.top.perMinShort' : 'ghistoryTab.top.perMin'), testid: 'group-commits-rate' });
  };
  const assign = (): TopItem[] => (facts.assignMs === null ? [] : [tile('assign', t('ghistoryTab.top.ms', { n: count(facts.assignMs) }), t(narrow ? 'ghistoryTab.top.assignShort' : 'ghistoryTab.top.assign'))]);
  // Under the consumer protocol Kafka counts the changes of the last hour, and tells neither their hour nor their member.
  const { changes } = facts;
  const changed = () => tn('ghistoryTab.top.changes', changes!.count, { count: count(changes!.count) });
  /** The rebalances that did not make it late: a figure among the others. */
  const apart = (): TopItem[] => {
    const l = story.moves.at(-1);
    if (changes) return [tile('moves', changed(), changes.last === null ? t('ghistoryTab.top.unnamedShort') : t('ghistoryTab.top.lastAround', { time: hour(changes.last) }))];
    return l && moment ? [tile('moves', counted(rebalances.length ? 'ghistoryTab.top.turns' : 'ghistoryTab.top.comings', story.turns), t('ghistoryTab.top.last', { when: at(l.at) }))] : [];
  };
  // A share group commits nothing and does not rebalance: its members only come and go.
  const sharing = (group.group.type ?? group.summary.type) === 'share';
  const paced = () => (sharing ? [] : [pace()]);
  const usual = () => [rung(), ...paced(), ...apart(), ...assign()];
  const atEpoch = () => (sharing ? t('ghistoryTab.top.shared') : t('ghistoryTab.top.atEpoch', { epoch: epoch ?? DASH }));
  const said = (niveau: Verdict['niveau'], nom: string, texte: string, items: TopItem[]): Said => ({ verdict: { niveau, nom, texte }, items });

  // Late, the answer has the colour of its age; what moved far from the minute the lag began is not what disturbed it.
  const late = model.total.late ? lagTone(group.summary, model.total.behind) : undefined;
  const stirred = !moment || facts.often || facts.restless || moment.near > 0;
  const epoch = group.group.assignment_epoch ?? group.group.epoch ?? null;
  const exact = story.moves.filter((m) => m.exact);
  // Without the stream a classic group has only the changes seen between two captures: undated, but rebalances all the same.
  const rebalances = sharing ? [] : exact.length ? exact : epoch === null ? story.moves : [];
  // Under way as this is read: the answer before what the past hours counted.
  if (facts.going) {
    const { s } = facts.going;
    const long = !!group.summary.rebalances?.over;
    return said(late ?? (long ? 'warn' : 'note'), s === null || s < 60 ? t('ghistoryTab.top.going') : t('ghistoryTab.top.goingFor', { d: span(s) }), t(long ? 'ghistoryTab.top.goingLong' : 'ghistoryTab.top.goingText'), [
      ...(members.length ? [tile('members', tn('ghistoryTab.top.present', members.length), atEpoch())] : []), rung(), ...paced(), ...apart(), ...assign(),
    ]);
  }

  // Somebody Kafka does not know reads a manual group not judged stopped: it has no member and is not left alone.
  const unnamed = group.summary.coordination === 'manual' && group.summary.active !== 'inactive';
  if (!members.length && !unnamed) {
    // Of a group whose coordinator is lost, Kafka tells no member: that is not "no member".
    if (group.coord_lost) return said('mute', t('ghistoryTab.top.unknown'), t('ghistoryTab.top.coordLost'), [rung(), ...paced()]);
    const gone = moment?.kind === 'gone' ? moment : null;
    const since = commits.last ?? gone?.at ?? null;
    const lag = model.total.lag ?? group.summary.lag ?? null;
    const lost = model.total.lost ?? group.summary.lost ?? 0;
    const items = [
      tile('members', t('ghistoryTab.top.members'), since === null ? '' : now - since >= DAY ? t('ghistoryTab.top.sinceDay', { date: date(since) }) : t('ghistoryTab.top.since', { time: hour(since) }), { niveau: 'bad' }),
      rung(),
      tile('unread', lag === null ? null : fine(lag - lost), t('ghistoryTab.top.unread'), { niveau: 'bad' }),
    ];
    if (gone) return said('bad', tn('ghistoryTab.top.allLeave', gone.left ?? 1, { at: at(gone.at) }), tn('ghistoryTab.top.nobodyReads', model.total.partitions), items);
    if (commits.last !== null) return said('bad', t('ghistoryTab.top.lastCommit', { when: ago(commits.last) }), t('ghistoryTab.top.noneSince'), items);
    return said('bad', t('ghistoryTab.top.noMember'), t('ghistoryTab.top.nobodyReadsIt'), items);
  }

  if (rebalances.length && stirred && story.turns > 0) {
    const mover = story.mover;
    const cadence = mover?.every === undefined ? '' : t('ghistoryTab.top.every', { v: span(mover.every).replace(/^1 (?=min|h)/, '').replace(/ 00$/, '') });
    const nobody = t('ghistoryTab.top.moved');
    const text = !mover ? nobody : mover.departures && mover.arrivals ? t('ghistoryTab.top.comesAndGoes', { who: mover.key, every: cadence }) : mover.departures ? t('ghistoryTab.top.leaves', { who: mover.key, every: cadence }) : t('ghistoryTab.top.arrives', { who: mover.key });
    const stopped = story.stoppedMs / 1000;
    // « Each » only when every duration is written alike; else the longest. A bound is a minimum.
    const longest = exact.filter((m) => m.durationMs !== undefined).sort((a, b) => b.durationMs! - a.durationMs!)[0];
    const sayLast = (m: { durationMs?: number; durationBound?: boolean }) => (m.durationBound ? t('ghistoryTab.top.atLeast', { n: span(m.durationMs! / 1000) }) : span(m.durationMs! / 1000));
    const lasts = exact.map((m) => (m.durationMs === undefined ? null : sayLast(m)));
    const same = lasts.length > 0 && lasts.every((x) => x !== null && x === lasts[0]);
    const measured = !story.stoppedAtLeast && !story.atLeast;
    const floorShare = !measured;
    const label = facts.stop === 'none' ? t('ghistoryTab.top.noFullStopWhy') : facts.stop === 'unknown' ? t('ghistoryTab.top.stopped') : facts.often
      ? t(`ghistoryTab.top.stopped${narrow ? 'Short' : 'Share'}${floorShare ? 'AtLeast' : ''}` as 'ghistoryTab.top.stoppedShare', { p: Math.round((100 * stopped) / (now - facts.since)) })
      : !longest ? t('ghistoryTab.top.stopped') : same ? t('ghistoryTab.top.stoppedEach', { v: sayLast(longest) }) : t('ghistoryTab.top.stoppedMost', { v: t(longest.durationBound ? 'ghistoryTab.moves.longestAtLeast' : 'ghistoryTab.moves.longest', { d: span(longest.durationMs! / 1000) }) });
    const one = !!mover && mover.departures === story.departures && mover.arrivals === story.arrivals;
    return said(late ?? (facts.restless || facts.often ? 'warn' : 'note'), counted('ghistoryTab.top.rebalances', story.turns, { h: period }), text, [
      tile('stopped', facts.stop === 'none' ? t('ghistoryTab.top.noFullStop') : facts.stop === 'unknown' ? null : exact.some((m) => m.durationMs !== undefined) ? (measured ? span(stopped) : t('ghistoryTab.top.atLeast', { n: span(stopped) })) : null, label, { niveau: facts.often ? 'warn' : undefined }),
      tile('departures', counted('ghistoryTab.top.departures', story.departures), `${counted('ghistoryTab.top.returns', story.arrivals)}${one ? t(narrow ? 'ghistoryTab.top.sameMemberShort' : 'ghistoryTab.top.sameMember') : ''}`),
      rung(), ...paced(),
    ]);
  }

  const kept = tile('stops', t('ghistoryTab.top.noStop'), t('ghistoryTab.top.noPause'));
  if (changes && stirred && (changes.over || !model.total.late)) {
    return said(changes.over ? (late ?? 'warn') : 'note', changed(), t('ghistoryTab.top.unnamed'), [
      tile('members', tn('ghistoryTab.top.present', members.length), atEpoch()), kept, rung(), ...paced(),
    ]);
  }

  if (story.moves.length && stirred) {
    const last = story.moves[story.moves.length - 1];
    const gone = !last.joined.length && !!last.left.length;
    const who = (gone ? last.left[0] : last.joined[0]) ?? story.mover?.key ?? '';
    const there = model.members.find((m) => m.client === who || m.instance === who);
    const nom = story.departures
      ? t('ghistoryTab.top.joinedLeft', { a: least(count(story.arrivals)), d: least(count(story.departures)), at: at(last.at) })
      : counted('ghistoryTab.top.joinedOnly', story.arrivals, { at: at(last.at) });
    return said('warn', nom, t(gone ? 'ghistoryTab.top.hasLeft' : there && there.read === 0 ? 'ghistoryTab.top.isThereIdle' : 'ghistoryTab.top.isThere', { who }), [
      tile('members', tn('ghistoryTab.top.fromTo', members.length, { a: count(members.length - story.arrivals + story.departures) }), atEpoch()),
      // The members of a classic group came and went with nobody to stop: no rebalance counts, and nothing is said of another protocol.
      ...(sharing || epoch === null ? [] : [kept]), rung(), ...paced(),
    ]);
  }

  const change = moment?.change;
  if (moment && change) {
    // The minutes between the two hours as they are written.
    const gap = (Math.floor(moment.at / 60) - Math.floor(change.at / 60)) * 60;
    return said(late ?? 'warn', gap ? t('ghistoryTab.top.change', { d: span(gap) }) : t('ghistoryTab.top.changeSame'), t('ghistoryTab.top.changeText', { time: when(change.at, now), text: change.text }), usual());
  }

  const around = moment?.around;
  const slowed = around?.slowed;
  if (moment && around && (slowed?.who === 'group' || slowed?.who === 'machine' || slowed?.who === 'member')) {
    const one = slowed.who === 'member' ? around.members.find((m) => m.name === slowed.member && m.host === slowed.host) : slowed.who === 'machine' ? around.machines.find((m) => m.host === slowed.host) : around.group;
    const [a, b] = one?.read ?? [null, null];
    const most = Math.max(a ?? 0, b ?? 0);
    const who = slowed.who === 'member' ? slowed.member! : slowed.who === 'machine' ? slowed.host! : t('ghistoryTab.top.wholeGroup');
    return said(late ?? 'warn', t('ghistoryTab.top.slows', { who, at: at(moment.at) }), t('ghistoryTab.top.slowsFrom', { a: per(a, most), b: per(b, most) }), usual());
  }

  // Without the grids, the past says nothing: what the detail says, and the rest is added when it comes.
  if (pending) return said(model.total.late ? (late ?? 'warn') : 'mute', tn(model.total.late ? 'glag.top.late' : 'gactivity.top.lateOf', model.total.late ? model.total.late : model.total.partitions, model.total.late ? { total: count(model.total.partitions) } : { late: 0 }), '', usual());

  if (model.total.late) {
    const since = model.spell?.since;
    const nom = since === undefined ? t('ghistoryTab.top.lateBefore', { time: when(model.since, now) }) : t('ghistoryTab.top.late', { time: when(since, now) });
    return said(late ?? 'warn', nom, t(slowed?.who === 'unknown' ? 'ghistory.slowed.unknown' : 'ghistoryTab.top.unexplained'), usual());
  }

  const was = facts.caught;
  if (was?.until !== undefined) {
    const from = was.since ?? model.win.from;
    const inside = <T>(cells: T[]) => cells.filter((_, i) => model.win.from + (i + 1) * model.win.step > from && model.win.from + i * model.win.step < was.until!);
    const highest = (l: (number | null)[]) => {
      const known = l.filter((v): v is number => v !== null);
      return known.length ? Math.max(...known) : null;
    };
    const nom = was.since === undefined ? t('ghistoryTab.top.caughtOpen', { b: when(was.until, now) }) : t('ghistoryTab.top.caught', { s: stretch(was.since, was.until, now) });
    return said('note', nom, t('ghistoryTab.top.caughtPeak', { d: span(highest(inside(model.total.behindCells))), n: count(highest(inside(model.total.lagCells))) }), usual());
  }

  if (facts.unread) return said('mute', t('ghistoryTab.top.chronicleUnread'), t('ghistoryTab.top.chronicleUnreadText'), usual());
  return said('ok', t('ghistoryTab.top.nothing', { h: period }), unnamed ? t('ghistoryTab.top.readThrough') : tn('ghistoryTab.top.same', members.length), usual());
}
