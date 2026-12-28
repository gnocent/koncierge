// The journal of the History tab of a consumer group: what disturbed it, the latest first. Pure: the words are given, no Svelte, no DOM, no
// clock. It calculates again nothing that `facts` holds. A figure that is not known is a dash or is left out, never 0. Times are in seconds.
import type { GroupDetail } from '../../../lib/api/groups';
import { timeOfDay } from '../../../lib/format.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';
import { about, count, list, per, span, when } from '../../../lib/groupSay.ts';
import type { Move } from '../../../lib/groupStory.ts';
import { MARK_PICTOS } from '../../../lib/marks.ts';
import type { Picto } from '../../../lib/pictos';
import type { Shown } from './frame.ts';
import type { HistoryFacts } from './facts.ts';
import type { HistoryPick, Told } from './pick.ts';
import type { Words } from './top.ts';
import { holds } from './detail.ts';

export type Genre = 'departure' | 'return' | 'arrival' | 'changes' | 'others' | 'alert' | 'slow' | 'lag' | 'commit' | 'done' | 'calm' | 'uncollected';

export interface Line {
  key: string;
  genre: Genre;
  /** Its hour; null: a line of a whole period. `around`: not to the second. */
  at: number | null;
  around: boolean;
  when: string;
  what: string;
  pic: Picto | null;
  /** The small coloured bar of a departure, a return, an arrival. */
  chip: 'come' | 'go' | 'seen' | null;
  /** The sentence: a beginning in bold, its colour, what follows. */
  lead: string;
  bad: boolean;
  rest: string;
  /** Null: no length, or not known. */
  took: number | null;
  ongoing: boolean;
  tookText: string;
  /** Its length is drawn as a small bar. */
  bar: boolean;
  /** '' for what a line has nothing to say of, a dash for what is not known. */
  members: string;
  stable: string;
  /** No time at all before the next one. */
  restless: boolean;
  generation: string;
  /** The full name of an alert, for the bubble. */
  long?: string;
  /** The type of the event, the alert or the gesture. */
  type: string;
  pick: HistoryPick | null;
  /** Its rank among the lines of the moment: the least one is lit for it. */
  moment: number | null;
  /** The lines that this one holds. */
  folded: Line[];
}

export interface Journal {
  lines: Line[];
  /** More than one rebalance is dated: the columns of the members, the stable time and the generation. */
  dated: boolean;
  /** The longest rebalance. */
  most: number | null;
}

/** Past this many dated rebalances, the last ones are told and the others are one line. */
const MANY = 24;
const LAST = 6;

type Sorted = Line & { order: number };

const blank = { at: null, around: false, when: '', pic: null, chip: null, lead: '', bad: false, rest: '', took: null, ongoing: false, tookText: '', bar: false, members: '', stable: '', restless: false, generation: '', pick: null, moment: null, folded: [] };

export function journal({ model, facts, moves, group, shown = {}, narrow = false, words }: { model: GroupModel; facts: HistoryFacts; moves: Told[]; group: GroupDetail; shown?: Shown; narrow?: boolean; words: Words }): Journal {
  const { t, tn } = words;
  const { now } = model;
  const { story, moment, commits } = facts;
  const members = group.group?.members ?? [];
  const nobody = !members.length && !group.coord_lost && !(model.manual && model.members.length);
  const here = group.coord_lost && !members.length ? '' : count(members.length);
  const protocol = (group.group?.assignment_epoch ?? group.group?.epoch ?? null) !== null;

  const exact = moves.filter((m) => m.move.exact);
  const dated = exact.length > 1;
  const lengthOf = (m: Move) => (m.exact && m.durationMs !== undefined ? m.durationMs / 1000 : null);
  const lengths = moves.map((m) => lengthOf(m.move)).filter((v): v is number => v !== null);
  const partitions = model.total.partitions;

  /** To the second or to the minute, its date first when it is not today. */
  const clock = (s: number, seconds = true) => timeOfDay(s * 1000, seconds);
  const vers = (s: number) => t('ghistoryTab.table.around', { time: clock(s, false) });
  const apart = (a: number, b: number) => span((Math.floor(b / 60) - Math.floor(a / 60)) * 60);
  const line = (l: Partial<Sorted> & Pick<Sorted, 'key' | 'genre' | 'what'>): Sorted => ({ ...blank, type: l.genre, order: l.at ?? -Infinity, ...l });
  const lines: Sorted[] = [];
  const since = (at: number) => ({ took: now - at, tookText: span(now - at), ongoing: true });

  function phrase({ move, event }: Told): { rest: string; chip: Line['chip']; what: string; genre: Genre } {
    const left = move.left.length;
    const joined = move.joined.length;
    const d = event?.details ?? {};
    const after = typeof d.members === 'number' ? d.members : typeof d.to === 'number' ? d.to : null;
    const said = (who: string[]) => (who.length > 3 ? tn('ghistoryTab.table.members', who.length) : list(who));
    const genre: Genre = left ? 'departure' : !joined ? 'changes' : move.exact ? 'return' : 'arrival';
    const chip = genre === 'departure' ? 'go' : genre === 'return' ? 'come' : genre === 'arrival' ? 'seen' : null;
    const what = t(`ghistoryTab.table.what.${genre}` as Parameters<typeof t>[0]);
    const rest = (() => {
      if (!left && !joined) return t('ghistoryTab.table.unchanged');
      if (left && joined) return t('ghistoryTab.table.swap', { a: said(move.left), b: said(move.joined) });
      const names = left ? move.left : move.joined;
      const who = said(names);
      if (left && move.exact && after === 0) {
        const p = tn('ghistoryTab.table.partitions', partitions);
        return tn('ghistoryTab.table.allLeave', names.length, { who, p });
      }
      if (after === null) return tn(left ? 'ghistoryTab.table.leftAlone' : 'ghistoryTab.table.joinedAlone', names.length, { who });
      if (!move.exact) return tn(left ? 'ghistoryTab.table.left' : 'ghistoryTab.table.joined', names.length, { who, m: tn('ghistoryTab.table.members', after) });
      const p = tn('ghistoryTab.table.partitions', partitions);
      const short = narrow ? 'Short' : '';
      if (!left) return tn(`ghistoryTab.table.back${short}` as Parameters<typeof tn>[0], names.length, { who, p, k: count(after) });
      const others = tn(`ghistoryTab.table.others${short}` as Parameters<typeof tn>[0], after);
      return tn(`ghistoryTab.table.gone${short}` as Parameters<typeof tn>[0], names.length, { who, p, others });
    })();
    return { rest, chip, what, genre };
  }

  const generationOf = (m: Told) => (typeof m.event?.details.generation === 'number' ? m.event.details.generation : null);

  function told(m: Told): Sorted {
    const { move, event } = m;
    const p = phrase(m);
    const took = lengthOf(move);
    const next = move.exact ? exact[exact.indexOf(m) + 1] : undefined;
    const stable = !move.exact ? '–' : !next ? t('ghistoryTab.table.ongoing') : next.move.from - move.at < 1 ? t('ghistoryTab.table.noStable') : span(next.move.from - move.at);
    const d = event?.details ?? {};
    const after = typeof d.members === 'number' ? d.members : typeof d.to === 'number' ? d.to : null;
    const generation = generationOf(m);
    const previous = typeof d.previous_generation === 'number' ? d.previous_generation : null;
    const gone = moment?.kind === 'gone' && move.left.length > 0 && move.at === moment.at;
    return line({
      key: `move:${m.id}`,
      ...p,
      type: event?.type ?? 'group_members_changed',
      at: move.at,
      around: move.vague,
      when: move.vague ? vers(move.at) : clock(move.at),
      pic: p.chip ? null : 'balance',
      took,
      tookText: took !== null ? span(took) : protocol && !move.left.length && move.joined.length ? t('ghistoryTab.table.noStop') : t('ghistoryTab.table.unknownLength'),
      bar: dated && took !== null,
      members: count(after),
      stable,
      restless: !!next && next.move.from - move.at < 1,
      generation: generation === null ? '–' : previous === null ? String(generation) : `${previous} → ${generation}`,
      pick: { kind: 'move', id: m.id },
      moment: gone ? 1 : null,
    });
  }

  if (shown.move !== false) {
    const rest = exact.length > MANY ? exact.slice(0, -LAST) : [];
    lines.push(...moves.filter((m) => !rest.includes(m)).map(told));
    if (rest.length) {
      const first = rest[0];
      const last = rest[rest.length - 1];
      const mover = story.mover;
      // One who leaves and comes back: two rebalances make one round.
      const rounds = !!mover && rest.every((m) => [...m.move.joined, ...m.move.left].join() === mover.key);
      const n = rounds ? Math.round(rest.length / 2) : rest.length;
      const every = mover?.every === undefined ? '' : t('ghistoryTab.table.every', { v: span(mover.every).replace(/^1 (?=min|h)/, '').replace(/ 00$/, '') });
      const known = rest.map((m) => lengthOf(m.move)).filter((v): v is number => v !== null);
      const each = known.length ? known.reduce((a, v) => a + v, 0) / known.length : null;
      const a = generationOf(first);
      const b = generationOf(last);
      const counted = story.atLeast ? t('ghistoryTab.table.atLeast', { n: count(n) }) : count(n);
      lines.push(line({
        key: 'others',
        genre: 'others',
        what: tn('ghistoryTab.table.more', n, { count: counted }),
        pic: 'balance',
        at: last.move.at,
        when: t('ghistoryTab.table.from', { a: clock(first.move.from, false), b: clock(last.move.at, false) }),
        rest: rounds ? t('ghistoryTab.table.rounds', { who: mover!.key, every }) : t('ghistoryTab.table.changing'),
        took: each,
        tookText: each === null ? t('ghistoryTab.table.unknownLength') : t('ghistoryTab.table.each', { d: span(each) }),
        generation: a === null || b === null ? '–' : t('ghistoryTab.table.from', { a: String(a), b: String(b) }),
        folded: [...rest].reverse().map(told),
      }));
    }
  }

  const { changes } = facts;
  if (shown.move !== false && facts.going) {
    const { s } = facts.going;
    const epoch = group.group?.assignment_epoch ?? group.group?.epoch;
    lines.push(line({
      key: 'going',
      genre: 'changes',
      what: t('ghistoryTab.table.what.changes'),
      pic: 'balance',
      at: now - (s ?? 0),
      around: s !== null,
      when: s === null ? t('ghistoryTab.table.now') : vers(now - s),
      lead: t('ghistoryTab.table.going'),
      rest: t('ghistoryTab.table.goingText'),
      ...(s === null ? { tookText: '–' } : since(now - s)),
      members: here,
      stable: '–',
      generation: epoch === undefined ? '–' : String(epoch),
    }));
  }
  if (shown.move !== false && changes) {
    const epoch = group.group?.assignment_epoch ?? group.group?.epoch;
    lines.push(line({
      key: 'changes',
      genre: 'changes',
      what: t('ghistoryTab.table.what.changes'),
      pic: 'balance',
      at: changes.last ?? changes.from,
      around: true,
      when: vers(changes.last ?? changes.from),
      lead: tn('ghistoryTab.table.changed', changes.count, { count: count(changes.count) }),
      rest: t(narrow ? 'ghistoryTab.table.unnamedShort' : 'ghistoryTab.table.unnamed'),
      tookText: t('ghistoryTab.table.noStop'),
      members: here,
      stable: '–',
      generation: epoch === undefined ? '–' : String(epoch),
      pick: { kind: 'changes' },
    }));
  }

  const began = model.spell && model.spell.until === undefined ? model.spell.since : undefined;
  const gone = moment?.kind === 'gone';

  if (shown.alerts !== false) {
    const after = gone ? moment.at : began;
    for (const r of facts.rung) {
      const ended = r.until === null ? {} : { took: r.until - r.since, tookText: span(r.until - r.since), ongoing: false };
      lines.push(line({
        key: r.key,
        genre: 'alert',
        what: t('ghistoryTab.table.what.alert'),
        pic: 'bell',
        type: r.type,
        at: r.since,
        when: clock(r.since),
        lead: r.name,
        long: r.long,
        bad: true,
        rest: after !== undefined && r.since > after ? t(gone ? 'ghistoryTab.table.afterGone' : 'ghistoryTab.table.afterBegan', { d: apart(after, r.since) }) : '',
        ...since(r.since),
        ...ended,
        members: here,
        pick: { kind: 'fact', key: r.key },
      }));
    }
    for (const r of facts.near) {
      lines.push(line({
        key: r.key,
        genre: 'alert',
        what: t('ghistoryTab.table.what.alert'),
        pic: 'bell',
        type: r.type,
        at: r.since,
        when: clock(r.since),
        lead: r.name,
        long: r.long,
        rest: t('ghistoryTab.table.on', { kind: r.on!.kind, name: r.on!.name }),
        ...since(r.since),
        ...(r.until === null ? {} : { took: r.until - r.since, tookText: span(r.until - r.since), ongoing: false }),
        pick: { kind: 'fact', key: r.key },
      }));
    }
  }

  // What slowed down, when nothing that somebody did explains the moment.
  const around = moment?.around;
  if (moment && around && !gone && members.length && !moment.change) {
    const { who, host, member } = around.slowed;
    const one = who === 'member' ? around.members.find((m) => m.name === member && m.host === host) : who === 'machine' ? around.machines.find((m) => m.host === host) : who === 'group' ? around.group : undefined;
    if (one) {
      const [a, b] = one.read;
      const most = Math.max(a ?? 0, b ?? 0);
      const rest = who === 'group' ? [] : around.machines.filter((m) => m.host !== host);
      // « The others hold » only when each of them was measured, and did.
      const others = rest.every((m) => holds(m.read)) ? rest.length : 0;
      lines.push(line({
        key: 'slow',
        genre: 'slow',
        what: t(who === 'machine' ? 'ghistoryTab.table.what.machine' : who === 'member' ? 'ghistoryTab.table.what.member' : 'ghistoryTab.table.what.members'),
        pic: who === 'machine' ? 'machine' : 'people',
        at: moment.at,
        around: true,
        when: vers(moment.at),
        // The cause comes before the lag it explains.
        order: moment.at - 0.5,
        lead: who === 'member' ? member! : who === 'machine' ? host! : t('ghistoryTab.table.wholeGroup'),
        bad: true,
        rest: t('ghistoryTab.table.readsLess', { a: per(a, most), b: per(b, most) }) + (others > 0 && !narrow ? tn('ghistoryTab.table.hold', others) : ''),
        ...since(moment.at),
        ongoing: moment.still,
        members: here,
        pick: { kind: 'moment' },
        moment: 0,
      }));
    }
  }

  // The lag is always told.
  const lag = { genre: 'lag' as const, what: t('ghistoryTab.table.what.lag'), pic: 'queue' as const };
  if (began !== undefined) {
    const late = model.total.rows.filter((r) => r.late);
    const hosts = [...new Set(late.map((r) => r.host).filter((h): h is string => !!h))];
    const by = nobody || !hosts.length ? '' : hosts.length > 1 ? tn('ghistoryTab.table.byMachines', hosts.length) : t('ghistoryTab.table.byMachine', { host: hosts[0] });
    lines.push(line({
      ...lag,
      key: 'began',
      at: began,
      around: true,
      when: vers(began),
      rest: tn('ghistoryTab.table.began', late.length) + by,
      ...since(began),
      members: here,
      pick: moment?.kind === 'began' ? { kind: 'moment' } : null,
      moment: moment?.kind === 'began' ? 3 : null,
    }));
  } else if (model.total.late && !nobody) {
    lines.push(line({
      ...lag,
      key: 'before',
      at: model.win.from,
      around: true,
      when: t('ghistoryTab.table.before', { time: clock(model.since, false) }),
      rest: t('ghistoryTab.table.already'),
      ...since(model.win.from),
      tookText: t('ghistoryTab.table.atLeastFor', { d: about(now - model.since) }),
    }));
  }
  if (moment?.kind === 'rises') {
    lines.push(line({
      ...lag,
      key: 'rises',
      at: moment.at,
      around: true,
      when: vers(moment.at),
      rest: t('ghistoryTab.table.rises') + (moment.change ? t('ghistoryTab.table.afterChange', { d: apart(moment.change.at, moment.at) }) : ''),
      ...since(moment.at),
      pick: { kind: 'moment' },
      moment: 2,
    }));
  }
  const was = facts.caught;
  if (was?.until !== undefined) {
    const from = was.since ?? model.win.from;
    const highest = (cells: (number | null)[]) => {
      const known = cells.filter((v, i): v is number => v !== null && model.win.from + (i + 1) * model.win.step > from && model.win.from + i * model.win.step < was.until!);
      return known.length ? Math.max(...known) : null;
    };
    const d = highest(model.total.behindCells);
    const n = highest(model.total.lagCells);
    lines.push(line({
      ...lag,
      key: 'caught',
      at: from,
      around: true,
      when: was.since === undefined ? t('ghistoryTab.table.before', { time: clock(from, false) }) : vers(from),
      rest: d === null || n === null ? t('ghistoryTab.table.caughtAlone') : tn('ghistoryTab.table.caught', n, { d: span(d), count: count(n) }),
      took: was.until - from,
      tookText: span(was.until - from),
      pick: { kind: 'caught' },
    }));
  }

  if (shown.done !== false) {
    for (const d of facts.done) {
      lines.push(line({
        key: d.mark.key,
        genre: 'done',
        what: t(`ghistoryTab.table.done.${d.mark.kind}` as Parameters<typeof t>[0]),
        pic: MARK_PICTOS[d.mark.kind],
        type: d.mark.type,
        at: d.at,
        when: clock(d.at),
        lead: d.text,
        rest: d.by ? t('ghistoryTab.table.by', { who: d.by }) : '',
        pick: { kind: 'fact', key: d.mark.key },
      }));
    }
  }

  if (shown.commit !== false && nobody && commits.last !== null) {
    lines.push(line({
      key: 'commit',
      genre: 'commit',
      what: t('ghistoryTab.table.what.commit'),
      pic: 'stamp',
      at: commits.last,
      when: clock(commits.last),
      rest: t('ghistoryTab.table.lastCommit'),
      ...since(commits.last),
      pick: { kind: 'commits' },
    }));
  }

  lines.sort((a, b) => b.order - a.order);

  // What did not happen, in one line; a kind that is hidden is not spoken of.
  const rebalanced = !!facts.going || exact.length > 0 || !!changes || (!protocol && moves.length > 0);
  const outs = moves.some((m) => m.move.left.length);
  const ins = moves.some((m) => m.move.joined.length);
  const calm = [
    shown.move !== false && !rebalanced && 'rebalance',
    shown.move !== false && !outs && !changes && !facts.going && (ins ? 'departure' : nobody ? 'arrival' : 'both'),
    shown.alerts !== false && !facts.unread && !facts.rung.length && 'alert',
    shown.done !== false && !facts.unread && !facts.done.length && 'gesture',
  ].filter((v): v is string => !!v);
  const word = (form: 'one' | 'nor', k: string) => t(`ghistoryTab.table.calm.${form}.${k}` as Parameters<typeof t>[0]);
  const no = calm.length === 1 ? word('one', calm[0]) : calm.map((k) => word('nor', k)).join(', ');
  const old = commits.last !== null && now - commits.last > 60 ? commits.last : null;
  const rate = shown.commit === false || nobody || commits.now === null ? ''
    : commits.steady && old === null ? tn('ghistoryTab.table.flowSteady', Math.round(commits.now), { count: count(commits.now) })
      : t('ghistoryTab.table.flow', { n: count(commits.now), when: old === null ? t('ghistoryTab.table.now') : t('ghistoryTab.table.atHour', { time: clock(old, false) }) });
  const said = [no, rate].filter(Boolean).join(t('ghistoryTab.table.semi'));
  const partial = model.cut || story.atLeast;
  if (said) {
    lines.push(line({
      key: 'calm',
      genre: 'calm',
      what: t('ghistoryTab.table.what.calm'),
      when: partial ? t('ghistoryTab.table.since', { time: when(facts.since, now) }) : t('ghistoryTab.table.in', { h: about(now - facts.since) }),
      rest: said.charAt(0).toUpperCase() + said.slice(1),
    }));
  }
  if (facts.unread && (shown.alerts !== false || shown.done !== false)) {
    lines.push(line({
      key: 'unread',
      genre: 'uncollected',
      what: t('ghistoryTab.table.what.unread'),
      rest: t('ghistoryTab.table.chronicleUnread'),
    }));
  }
  if (model.cut) {
    lines.push(line({
      key: 'uncollected',
      genre: 'uncollected',
      what: t('ghistoryTab.table.what.uncollected'),
      when: t('ghistoryTab.table.before', { time: clock(facts.since, false) }),
      rest: t('ghistoryTab.table.nothingKnown'),
    }));
  }

  return { lines: lines.map(({ order: _, ...l }) => l), dated, most: lengths.length ? Math.max(...lengths) : null };
}
