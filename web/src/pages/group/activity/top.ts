// The answer and the five figures at the head of Activity: the same measures in the same order for every consumer group. Pure: the words
// are given, no Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { GroupDetail, VerdictName } from '../../../lib/api/groups';
import { bytes, num } from '../../../lib/format.ts';
import type { DayStory } from '../../../lib/groupDay.ts';
import { BAD_MS, LATE_MS, paceOf, serverWord, groupLate, wordKey } from '../../../lib/groupFacts.ts';
import { type GroupModel, unmeasured } from '../../../lib/groupModel.ts';
import { about, between, count, DASH, date, hour, kilo, list, part, per, span, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { lagTone } from '../../../lib/level.ts';
import { verdictSource } from '../../../lib/verdict.ts';
import type { View } from '../tabs';
import { unreadTopics } from './facts.ts';

export interface Words { t: typeof t; tn: typeof tn }
/** A figure, and the tab that explains it. */
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string; to: View };

const DAY = 86_400;
const NAMED = 5;

/** « en 24 h », « en 7 j », or « depuis 15:10 » when the period was cut. */
export function within(model: GroupModel, { t }: Words): string {
  if (model.cut) return t('gactivity.since', { time: when(model.since, model.now) });
  const hours = Math.round((model.now - model.win.from) / 3600);
  return hours > 48 ? t('gactivity.inDays', { n: Math.round(hours / 24) }) : t('gactivity.inHours', { n: hours });
}

const lastAdvance = (model: GroupModel) => {
  const known = model.rows.map((r) => r.lastAdvance).filter((v): v is number => v !== null);
  return known.length ? Math.max(...known) : null;
};

/** At a past date without the positions by partition: what the view was late by, and what it had waiting over the period. */
function goneVerdict(model: GroupModel, { t }: Words): Verdict {
  const { total, now, win } = model;
  const time = hour(now);
  const late = total.behind !== null && total.behind >= LATE_MS / 1000;
  const nom = late ? t('gactivity.top.lateAt', { d: total.open ? t('gactivity.top.over', { d: span(total.behind) }) : span(total.behind), time })
    : total.behind !== null || total.lag === 0 ? t('gactivity.top.upAt', { time })
    : t('gactivity.top.unreadAt', { n: kilo(total.lag), time });
  const known = total.lagCells.filter((v): v is number => v !== null);
  const peak = known.length ? Math.max(...known) : 0;
  // Said only when the total rose over the period.
  const rose = peak > Math.min(...known);
  const texte = rose ? t('gactivity.top.mostUnread', { n: kilo(peak), time: when(win.from + (total.lagCells.indexOf(peak) + 0.5) * win.step, now) }) : '';
  // Green says up to date and nothing else: without an age, what waits is not judged.
  const age = total.behind;
  const niveau = age === null ? (total.lag === 0 ? 'ok' : 'mute') : age >= BAD_MS / 1000 ? 'bad' : late ? 'warn' : 'ok';
  return { niveau, nom, texte };
}

function verdictOf(model: GroupModel, story: DayStory, tone: 'warn' | 'bad', rises: number | null, unjudged: boolean, words: Words, since: number | null, word: ReturnType<typeof serverWord<VerdictName>>, s: GroupDetail['summary']): Verdict {
  const { t, tn } = words;
  const { total, now, win, cut } = model;
  const n = total.partitions;
  const lateOf = () => tn('gactivity.top.lateOf', n, { late: count(total.late) });
  // Under « Lent », the lag is said already.
  const partsOf = () => tn('gactivity.top.partsOf', n, { late: count(total.late) });
  const off = unreadTopics(model)[0];
  const sp = story.spell;

  if (!model.members.length) {
    const at = lastAdvance(model);
    const silent = at === null ? t('gactivity.top.silent') : t('gactivity.top.silentSince', { time: now - at < DAY ? when(at, now) : t('gactivity.top.day', { date: date(at) }) });
    // The server did not judge it: its word, and no colour.
    if (unjudged) return { niveau: 'mute', nom: t('verdict.unknown'), texte: lateOf() };
    // Nothing late and nothing the server holds against it: a group switched off.
    if (!word && !total.late && !model.manual) return { niveau: 'mute', nom: t('verdict.idle'), texte: lateOf() + (total.undated ? tn('gactivity.top.undatedAlso', total.undated) : '') };
    return { niveau: 'bad', nom: silent, texte: lateOf() };
  }
  if (off) {
    // How long is said only of readings that are all there, and all 0.
    const silent = off.readCells.length > 0 && off.readCells.every((v) => v === 0);
    const texte = !silent ? t('gactivity.topic.past') : cut ? t('gactivity.top.nothingSince', { time: when(model.since, now) }) : t('gactivity.top.nothingDay', { d: about(now - model.since) });
    return { niveau: 'bad', nom: t('gactivity.top.unread', { topic: off.name }), texte };
  }
  if (total.late > 0) {
    const since = sp?.since;
    const nom = since !== undefined ? t('gactivity.top.slowSince', { time: when(since, now) })
      : cut ? t('gactivity.top.slowAtLeast', { time: when(model.since, now) })
      : t('gactivity.top.slowDay', { d: about(now - model.since) });
    const hosts = new Set(story.late.map((r) => r.host));
    const one = model.machines.length > 1 && story.late.length > 1 && hosts.size === 1 && !hosts.has(null);
    const more = rises !== null ? t('gactivity.top.rising', { time: when(rises, now) }) : one ? t('gactivity.top.oneMachine') : '';
    // The server's word when it says more than a slow read: never « slow » under a pill that says blocked or stopped.
    return { niveau: tone, nom: word && word !== 'slow' ? t(wordKey(word, s)) : nom, texte: partsOf() + more + (total.undated ? tn('gactivity.top.undatedAlso', total.undated) : '') };
  }
  if (story.restless) {
    const hours = Math.round((now - win.from) / 3600);
    const period = hours > 48 ? t('gactivity.top.days', { n: Math.round(hours / 24) }) : t('gactivity.top.hours', { n: hours });
    const some = since !== null && since > win.from;
    return { niveau: 'warn', nom: tn(some ? 'gactivity.top.rebalancesAtLeast' : 'gactivity.top.rebalances', story.counted, { period }), texte: total.undated ? tn('gactivity.top.undated', total.undated) : t('gactivity.top.noLag') };
  }
  if (story.alone.length) {
    const names = story.alone.map((r) => `p${r.partition}`);
    const said = names.length > NAMED ? `${names.slice(0, NAMED).join(', ')}, …` : list(names);
    return { niveau: 'warn', nom: tn('gactivity.top.alone', names.length), texte: t('gactivity.top.aloneNoLag', { list: said }) };
  }
  const unsure = total.undated + unmeasured(model.rows);
  if (unsure) return { niveau: 'mute', nom: tn('gactivity.top.undated', unsure), texte: tn('gactivity.top.partsAll', n) };
  if (sp?.until !== undefined) {
    // Still late in the last column: it caught up somewhere within it.
    const lastStart = win.from + (win.cols - 1) * win.step;
    if (sp.until === now && (total.behindCells.at(-1) ?? 0) >= LATE_MS / 1000) return { niveau: 'ok', nom: t('gactivity.top.caughtUp', { d: span(Math.max(60, now - lastStart)) }), texte: t('gactivity.top.noLagNow') };
    const d = span(sp.until - (sp.since ?? win.from));
    return { niveau: 'ok', nom: t('gactivity.top.upSince', { time: when(sp.until, now) }), texte: t('gactivity.top.wasLate', { d: sp.since === undefined ? t('gactivity.top.over', { d }) : d }) };
  }
  return { niveau: 'ok', nom: t('gactivity.top.keeps'), texte: t('gactivity.top.noLagIn', { within: within(model, words) }) };
}

/** `rises`: when a lag already there began to rise again (`risesOf`). */
/** How a manual group is judged, said in the bubble of the verdict: nothing for one judged stopped, whose verdict says it. */
export function manualSaid(s: GroupDetail['summary'], at: number | undefined, { t }: Words): string | undefined {
  if (s.active === 'inactive') return undefined;
  if (s.active === 'active') return t(s.active_source === 'stream' ? 'group.manual.active' : 'group.manual.activePositions');
  if (s.active === 'unknown') return t('group.manual.unknown');
  return t(at === undefined ? 'group.manual.pending' : 'group.manual.past');
}

export function topline({ model, story, detail, at, words, rises = null, short = false, since = null, volume, pending = false }: { /** What is read of what is produced, in bytes, in words; undefined when the size of the messages is not known. */ volume?: (read: number | null, produced: number | null) => string | undefined; /** The grids are not there: nothing is said of the past. */ pending?: boolean; since?: number | null; short?: boolean; model: GroupModel; story: DayStory; detail: GroupDetail; at: number | undefined; words: Words; rises?: number | null }): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const s = detail.summary;
  const { total } = model;
  const none = !model.members.length;
  // Nobody listed is red only when the server judged it so.
  // Of a group whose coordinator is lost, Kafka tells no member: that is not "no member", and it is read first.
  const lost_ = none && !!detail.coord_lost;
  // A date long past: no partition, only the readings by topic and the total.
  const gone = at !== undefined && !model.rows.length;
  const behindNow = groupLate(total, model.rows.length);
  const tone = lagTone(s, total.behind);
  const word = serverWord(s.verdict?.name);
  // Red figures for nobody listed: something is late, or the server holds something against the group.
  const alarm = none && !lost_ && s.verdict?.name !== 'unknown' && (!!word || behindNow || model.manual);
  const past = model.rows.filter((r) => r.past > 0).length;
  // A narrow line takes the short label of a figure, and the bubble keeps the long one.
  const label = (long: string, brief: string) => (short ? { libelle: brief, bulle: long } : { libelle: long });
  const tile = (id: string, to: View, valeur: string | null, libelle: string | { libelle: string; bulle?: string }, more: Partial<TopItem> = {}, why?: string): TopItem => ({
    id, to, testid: `group-top-${id}`, ...(typeof libelle === 'string' ? { libelle } : libelle),
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: why ?? t('gactivity.top.unmeasured'), niveau: undefined } : {}),
  });
  // The mean size of a message, from what the group reads or has to read: known for one topic only.
  const size = model.topics.length !== 1 ? null
    : s.read_bytes !== undefined && total.read ? s.read_bytes / total.read
    : s.lag_bytes !== undefined && total.lag ? s.lag_bytes / total.lag : null;

  // With several topics, the sum of the rows; with one, the base of the catch-up, which the server says.
  const single = model.topics.length > 1 ? undefined : s.catchup;
  // The same pair as on Lag: where the two rates of a partition are known, so that both tabs say one share and one figure produced.
  const pair = model.rows.length && model.rows.length >= total.partitions && total.read !== null && total.produced !== null ? paceOf(model.rows) : null;
  const read = pair?.read ?? single?.read ?? total.read;
  const produced = pair?.produced ?? single?.produced ?? total.produced;

  // Bytes are messages times their mean size: an estimate, or a floor when a topic has no known size.
  const estimate = (n: number, floor = false) => `${n === 0 && !floor ? '' : floor ? '≥ ' : '≈ '}${bytes(n)}/s`;
  const bytesRead = none && !lost_ ? estimate(0) : s.read_bytes === undefined ? null : estimate(s.read_bytes, s.bytes_partial);
  const first = tile('read', 'description', bytesRead, label(tn('gactivity.top.readOn', total.partitions - past), tn('gactivity.top.readOnShort', total.partitions - past)), alarm ? { niveau: 'bad' } : {}, t('gactivity.top.noSize'));

  let share: TopItem;
  if (none) share = tile('share', 'topics', produced === null ? null : t('gactivity.rate', { v: per(produced) }), size !== null && produced !== null ? label(t('gactivity.top.producedSize', { size: estimate(size * produced) }), t('gactivity.top.producedSizeShort', { size: estimate(size * produced) })) : t('gactivity.top.produced'));
  else if (past) share = tile('share', 'topics', read === null ? null : t('gactivity.rate', { v: per(read) }), t('gactivity.top.readOf', { v: per(produced) }), { bulle: volume?.(read, produced) });
  else if (produced === 0) share = tile('share', 'topics', t('gactivity.nothing'), t('gactivity.top.nothingProduced'));
  else if (gone && produced === null && read !== null) share = tile('share', 'topics', t('gactivity.rate', { v: per(read) }), t('gactivity.top.readRate'));
  else {
    const said = label(t('gactivity.top.readShare', { read: per(read, produced), produced: per(produced) }), t('gactivity.top.readShareShort', { read: per(read, produced), produced: per(produced) }));
    share = tile('share', 'topics', read === null || produced === null ? null : t('gactivity.top.reads', { p: part(read, produced) }), said.libelle, { bulle: [said.bulle, volume?.(read, produced)].filter(Boolean).join(' · ') || undefined });
  }
  share.valeurTestid = 'group-catchup';

  let age: TopItem;
  if (gone) {
    const value = total.behind === null ? null : total.open ? t('gactivity.top.over', { d: span(total.behind) }) : span(total.behind);
    age = tile('age', 'topics', value, behindNow ? label(t('gactivity.top.oldest'), t('gactivity.top.oldestShort')) : t('gactivity.top.lagAt', { time: hour(model.now) }), behindNow ? { niveau: tone } : {});
  } else if (behindNow) {
    const b = s.behind;
    const ms = b ? (b.age ?? b.hi ?? b.lo) : undefined;
    const value = ms === undefined ? null : b?.open ? t('gactivity.top.over', { d: span(ms / 1000) }) : span(ms / 1000);
    age = tile('age', 'topics', value, none && !lost_ ? t('gactivity.top.unreadSince') : label(t('gactivity.top.oldest'), t('gactivity.top.oldestShort')), { niveau: alarm ? 'bad' : none ? undefined : tone });
  } else if (model.total.undated) {
    age = tile('age', 'topics', null, t('gactivity.top.most', { within: within(model, words) }), {}, tn('gactivity.top.undated', total.undated));
  } else {
    const known = total.behindCells.filter((v): v is number => v !== null);
    age = tile('age', 'topics', known.length ? span(Math.max(...known)) : null, t('gactivity.top.most', { within: within(model, words) }));
  }
  age.valeurTestid = 'group-behind';

  const lost = total.lost ?? s.lost ?? 0;
  const lag = total.lag ?? s.lag ?? null;
  const unreadItem = lost > 0
    ? tile('lag', 'topics', lag === null ? null : count(lag - lost), label(t('gactivity.top.readable'), t('gactivity.top.readableShort')), { niveau: 'bad' })
    : tile('lag', 'topics', lag === null ? null : count(lag), (lag ?? 0) > 1 ? (s.lag_bytes === undefined ? t('gactivity.top.unreadMany') : label(t('gactivity.top.unreadSize', { size: bytes(s.lag_bytes) }), t('gactivity.top.unreadMany'))) : t('gactivity.top.unreadOne'), behindNow ? { niveau: 'bad' } : {});
  unreadItem.valeurTestid = 'group-lag';

  let last: TopItem;
  if (lost_) last = tile('members', 'members', t('gactivity.top.membersUnknown'), t('gactivity.top.membersWord'));
  else if (none && lost > 0) last = tile('members', 'members', count(lost), label(t('gactivity.top.erased'), t('gactivity.top.erasedShort')), { niveau: 'bad' });
  else if (none) {
    const left = at === undefined ? s.retention_left?.ms : undefined;
    last = tile('members', 'members', left === undefined ? null : span(left / 1000), t('gactivity.top.beforeLoss'), {}, t('gactivity.top.noLoss'));
  } else if (model.manual) {
    last = tile('members', 'flow', t('gactivity.top.unknown'), t('gactivity.top.memberCount'));
  } else {
    const reads = model.members.map((m) => m.read);
    const most = Math.max(0, ...reads.map((v) => v ?? 0));
    const said = between(reads, (v) => per(v, most));
    const several = new Set(reads.filter((v): v is number => v !== null).map((v) => per(v, most))).size > 1;
    const least = Math.min(...reads.map((v) => v ?? Infinity));
    // How many times the least the most is: nothing to say of equal shares, of a member that reads nothing or of one not measured.
    const ratio = several && least > 0 && reads.every((v) => v !== null) ? Math.round((most / least) * 10) / 10 : 1;
    const x = ratio > 1 ? num(ratio) : null;
    const times = (word: string) => (x === null ? word : t('gactivity.top.times', { word, x }));
    last = tile('members', 'members', said === DASH ? null : several ? t('gactivity.top.from', { range: said }) : said, label(times(t('gactivity.top.perMember')), times(t('gactivity.top.perMemberShort'))));
  }

  // At a past date, a figure that does not exist goes: it is not a tile to wait for.
  const items = [first, share, age, unreadItem, last].filter((i) => at === undefined || !i.indisponible);
  let verdict: Verdict = lost_ ? { niveau: 'mute', nom: t('gactivity.top.membersUnknownVerdict'), texte: t('gactivity.top.coordLost') }
    : gone ? goneVerdict(model, words) : verdictOf(model, story, tone, rises, s.verdict?.name === 'unknown', words, since, word, s);
  // Without the grids, the verdict says what the detail says; the rest is added, nothing is taken back.
  if (pending && !gone) verdict = { niveau: total.late ? tone : 'mute', nom: word ? words.t(wordKey(word, s)) : words.tn('gactivity.top.lateOf', total.partitions, { late: count(total.late) }), texte: '' };
  // The server says something is wrong: its word, never a good one of the screen.
  if (word && !lost_ && !gone && verdict.niveau === 'ok') verdict = { ...verdict, niveau: tone, nom: words.t(wordKey(word, s)) };
  const judged = model.manual ? manualSaid(s, at, words) : undefined;
  // Without a judgement on whether it runs, the verdict takes no colour.
  if (judged) verdict = { ...verdict, ...(s.active === 'active' ? {} : { niveau: 'mute' as const }), bulle: judged };
  // Where what the server judged was read, as the list of the groups says it.
  const source = s.verdict && !lost_ && !gone ? (verdictSource(s) ?? (['stopped', 'slow', 'hot_partition'].includes(s.verdict.name) ? 'captures' : undefined)) : undefined;
  if (source) verdict = { ...verdict, bulle: [verdict.bulle, t(`verdict.source.${source}`)].filter(Boolean).join(' · ') };
  return { verdict, items };
}
