// The answer and the figures at the head of the Lag tab of a consumer group: the first case that applies. Pure: the words are given, no
// Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { GroupDetail } from '../../../lib/api/groups';
import type { DayStory } from '../../../lib/groupDay.ts';
import { type GroupModel, unmeasured } from '../../../lib/groupModel.ts';
import { keepsUp, LATE_MS, hourlyGain, paceOf, serverWord, groupLate, wordKey } from '../../../lib/groupFacts.ts';
import { count, DASH, hour, kilo, part, per, span, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { lagTone } from '../../../lib/level.ts';
import { coincidesFigures } from '../../../lib/lagtrend.ts';
import { periodColumns } from '../../../lib/period.ts';
import { risesOf } from '../activity/frame.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

const DAY = 86_400;

interface Input {
  /** The grids are not there: nothing is said of the past. */
  pending?: boolean;
  model: GroupModel;
  story: DayStory;
  group: GroupDetail;
  /** ms; undefined: live. At a past date there is neither catch-up nor loss. */
  at: number | undefined;
  /** The period of the foot, as in the address. */
  period: string | null;
  narrow: boolean;
  words: Words;
  /** What is read of what is produced, in bytes, in words; undefined when the size of the messages is not known. */
  volume?: (read: number | null, produced: number | null) => string | undefined;
  /** How many partitions of the whole group have a lag that rises (retention summary); undefined: not measured, nothing is said. */
}

export function topline({ model, story, group, at, period, narrow, words, volume, pending = false }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const { total, members, now, win, rows } = model;
  const s = group.summary;
  const tone = lagTone(s, total.behind);
  const lag = total.lag ?? s.lag ?? null;
  const { produced } = total;
  // A total the page does not hold stays unknown; else read and produced are compared where both are known.
  const pair = total.read === null || produced === null ? null : rows.length && rows.length >= total.partitions ? paceOf(rows) : { read: total.read, produced };
  const read = pair?.read ?? null;
  const unpaired = pair && rows.length ? rows.filter((r) => r.read === null || r.produced === null).length : 0;
  // Without an age or without a lag: neither is judged.
  const unsure = total.undated + unmeasured(rows);
  /** « 3 partitions pas mesurées », after what else the verdict says. */
  const undated = (texte: string) => (unsure ? `${texte}${texte ? ' · ' : ''}${tn('glag.top.undated', unsure)}` : texte);

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}, why?: string): TopItem => ({
    id, testid: `group-lag-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: why ?? t('glag.top.unmeasured'), niveau: undefined } : {}),
  });
  /** The form of a phrase that agrees with a number: « 0 non lus », as the figures are read. */
  const many = (n: number | null) => (n === 1 ? 1 : 2);
  const n = (v: number | null) => (v === null ? null : count(v));
  const rate = (v: number | null) => (v === null ? null : t('glag.top.rate', { v: per(v) }));
  /** Positions beyond the page served are said, so that no sum passes for that of all. */
  const said = (texte: string) => (total.partitions > rows.length && rows.length ? `${texte}${texte ? ' · ' : ''}${tn('glag.top.partial', rows.length, { total: count(total.partitions) })}` : texte);

  if (!members.length) {
    // Of a consumer group whose coordinator is lost, Kafka tells no member: that is not "no member".
    if (group.coord_lost) return { verdict: { niveau: 'mute', nom: t('glag.top.unknown'), texte: t('glag.top.coordLost') }, items: [] };
    const advances = rows.map((r) => r.lastAdvance).filter((v): v is number => v !== null);
    const last = advances.length ? Math.max(...advances) : s.last_advance === undefined ? null : s.last_advance / 1000;
    const lost = total.lost ?? s.lost ?? null;
    const unread = tile('readable', lag === null ? null : count(lag - (lost ?? 0)), tn(lost === null ? 'glag.top.unread' : 'glag.top.readable', many(lag === null ? null : lag - (lost ?? 0))), { valeurTestid: 'group-lag' });
    const items = [unread];
    if (lost) items.push(tile('erased', count(lost), tn('glag.top.erased', many(lost)), { niveau: 'bad' }), tile('total', n(lag), tn('glag.top.unreadTotal', many(lag))));
    items.push(tile('produced', rate(produced), t('glag.top.producedUnread'), { valeurTestid: 'group-catchup' }));
    const texte = undated(said(last === null ? t('glag.top.noReader') : t('glag.top.readerSince', { time: when(last, now) })));
    // Not judged by the server, or nothing late and nothing it holds against the group: its word, and no colour.
    const late = groupLate(total, rows.length);
    const name = s.verdict?.name === 'unknown' ? 'unknown' : !serverWord(s.verdict?.name) && !late && !model.manual ? 'idle' : null;
    // Without a line, no partition can be counted late: the age is said.
    const nom = !rows.length && late ? t('glag.top.lateThen', { d: span(total.behind!) }) : tn('glag.top.lateNone', total.late, { total: count(total.partitions) });
    return {
      verdict: name ? { niveau: 'mute', nom: t(`verdict.${name}`), texte } : { niveau: 'bad', nom, texte },
      items,
    };
  }

  const past = rows.filter((r) => r.past > 0).length;
  const usual = s.usual?.lag?.value;
  const unreadLabel = (): string => (narrow || usual === undefined ? tn('glag.top.messages', many(lag)) : tn('glag.top.unreadUsual', many(lag), { usual: count(usual) }));

  if (past) {
    const fine = rows.filter((r) => !r.past && !r.late && r.behind !== null).length;
    const rest = total.partitions - past;
    return {
      verdict: { niveau: 'bad', nom: tn('glag.top.past', past, { total: count(total.partitions) }), texte: said(t('glag.top.pastWhy')) },
      items: [
        tile('others', t('glag.top.upToDate', { n: count(fine) }), !rest ? t('glag.top.noOthers') : fine === rest ? t('glag.top.others') : tn('glag.top.ofOthers', rest, { rest: count(rest) }), { valeurTestid: 'group-behind' }),
        // Nothing waits because every position is past the end: 0 would read as "up to date".
        tile('unread', lag === 0 && past === total.partitions ? t('glag.top.pastEnd') : n(lag), unreadLabel(), { valeurTestid: 'group-lag' }),
        tile('reads', rate(read), t('glag.top.readOfProduced', { produced: pair === null ? DASH : per(pair.produced) }), { valeurTestid: 'group-catchup', bulle: volume?.(read, pair?.produced ?? null) }),
      ],
    };
  }

  const context = (): string | undefined => {
    if (!s.lag_context) return undefined;
    const f = coincidesFigures(s.lag_context);
    if (!f) return t('lagtrend.co.nothing');
    const ratio = f.burst === undefined ? '' : per(f.burst);
    const pct = f.slowPct ?? 0;
    const topic = s.catchup?.topic ?? '';
    switch (f.kind) {
      case 'both': return t('lagtrend.co.both', { ratio, pct });
      case 'burst': return t('lagtrend.co.burst', { ratio, topic }).replace(' ()', '');
      case 'slow': return t('lagtrend.co.slow', { pct });
      case 'silentBurst': return t('lagtrend.co.silentBurst', { topic }).replace(' ()', '') + (f.slowPct === undefined ? '' : t('lagtrend.co.andSlow', { pct }));
      case 'short_history': return t('lagtrend.co.short', { n: f.ageDays ?? 0 });
      case 'few_days': return t('lagtrend.co.few');
      case 'no_series': return t('lagtrend.co.noSeries');
      case 'no_now': return t('lagtrend.co.noNow');
    }
    return t('lagtrend.co.nothing');
  };
  const reads = (late: boolean): TopItem => {
    const made = pair?.produced ?? null;
    const known = read !== null && !!made;
    const bulle = [volume?.(read, made), context(), unpaired ? tn('glag.top.undated', unpaired) : ''].filter(Boolean).join(' · ');
    // Once late, the catch-up figure is the one the testid `group-catchup` names.
    // Nothing produced is measured, not unknown: there is a rate read and no share of it.
    if (read !== null && made === 0) return tile('reads', per(read), t('glag.top.readsOfNothing'), { ...(late ? {} : { valeurTestid: 'group-catchup' }), ...(bulle ? { bulle } : {}) });
    return tile('reads', known ? t('glag.top.reads', { p: part(read, made) }) : null, t(narrow && known ? 'glag.top.readsShort' : late ? 'glag.top.readsOf' : 'glag.top.readsProduced', { read: per(read, made), produced: per(made) }), { ...(late ? {} : { valeurTestid: 'group-catchup' }), ...(bulle ? { bulle } : {}) });
  };

  // A date long past keeps the age by topic, not the partitions: who is late cannot be said.
  if (!rows.length && total.behind !== null && total.behind >= LATE_MS / 1000) {
    const d = total.open ? t('glag.top.over', { d: span(total.behind) }) : span(total.behind);
    return {
      verdict: { niveau: tone, nom: t('glag.top.lateThen', { d }), texte: t('glag.top.whichGone') },
      items: [tile('unread', n(lag), tn('glag.top.unreadThen', many(lag)), { niveau: tone, valeurTestid: 'group-lag' }), reads(true)],
    };
  }

  if (!total.late) {
    const items = [tile('unread', n(lag), tn(at === undefined ? 'glag.top.unreadNow' : 'glag.top.unreadThen', many(lag)), { valeurTestid: 'group-lag' }), reads(false)];
    const p95 = s.usual?.read_p95?.value;
    if (p95) items.push(tile('pace', rate(p95), t('glag.top.pace'), { bulle: t('glag.top.paceHelp') }));
    if (unsure) return { verdict: { niveau: 'mute', nom: t('glag.top.lagUnknown'), texte: said(undated('')) }, items };
    // Without an age, what waits is not judged: green says up to date and nothing else.
    if (total.behind === null && lag !== 0) return { verdict: { niveau: 'mute', nom: t('glag.top.lagUnknown'), texte: said('') }, items };
    const said_ = serverWord(s.verdict?.name);
    if (said_) return { verdict: { niveau: tone, nom: t(wordKey(said_, s)), texte: said(lastLag()) }, items };
    return { verdict: { niveau: 'ok', nom: t('glag.top.noneLate'), texte: said(lastLag()) }, items };
  }

  function lastLag(): string {
    const sp = story.spell;
    if (sp?.until !== undefined) {
      if (sp.since !== undefined && sp.peak !== null) return t('glag.top.lastLag', { d: span(sp.peak), time: when(sp.until, now) });
      return t('glag.top.lateBefore', { time: when(sp.until, now) });
    }
    if (total.behindCells.every((v) => v === null)) return '';
    const hours = period === null ? 24 : Math.round((periodColumns(period).cols * periodColumns(period).step) / 3600);
    const within = model.cut ? t('glag.top.sinceHour', { time: when(model.since, now) })
      : hours > 48 ? t('glag.top.inDays', { n: Math.round(hours / 24) }) : t('glag.top.inHours', { n: hours });
    return t(at === undefined ? 'glag.top.neverIn' : 'glag.top.neverInThen', { within });
  }

  // ── late
  const since = story.spell?.since ?? story.mark ?? undefined;
  const hosts = new Set(story.late.map((r) => r.host));
  const one = model.machines.length > 1 && hosts.size === 1 && !hosts.has(null);
  // Of now, among those that are late: over the day, a partition that catches up has risen all the same. When all of them do, « does not
  // catch up » already says it.
  const behind = at === undefined ? story.late.filter((x) => keepsUp(x.read, x.produced) === false).length : 0;
  const gaining = behind === story.late.length && s.catchup?.state === 'never' ? 0 : behind;
  const texte = pending ? '' : (since === undefined ? t('glag.top.lateAtLeast', { time: when(model.since, now) }) : t('glag.top.lateSince', { time: when(since, now) })) + (one ? t('glag.top.oneMachine') : '') + (gaining ? ` · ${tn('glag.top.rising', gaining)}` : '');

  const rising = s.catchup?.trend === 'rising' && s.catchup.since !== undefined ? s.catchup.since / 1000 : null;
  const rises = risesOf(model, story, rising);
  // « Keeping pace » is said of the whole: the late partitions are judged on their own.
  const pace = paceOf(story.late);
  // Messages a second the lag gains: produced less read.
  const [r, p] = pace ? [pace.read, pace.produced] : [read, pair?.produced ?? null];
  // A lag said stable does not gain anything an hour.
  const hourly = hourlyGain(r, p, at === undefined && s.catchup?.state === 'keeping_pace' && !(pace?.produced && !keepsUp(pace.read, pace.produced))) ?? 0;
  const unread = tile('unread', lag === null ? null : lag >= 1e6 ? kilo(lag) : count(lag), rises === null ? unreadLabel() : narrow ? t('glag.top.risingShort', { time: when(rises, now) }) : tn('glag.top.unreadRising', many(lag), { time: when(rises, now) }), {
    niveau: tone, valeurTestid: 'group-lag',
    ...(hourly && lag !== null ? { unite: hourly > 0 ? `↗ +${kilo(hourly)}/h` : `↘ −${kilo(-hourly)}/h` } : {}),
  });
  const age = total.behind === null ? null : total.open ? t('glag.top.over', { d: span(total.behind) }) : span(total.behind);
  const items = [unread, tile('age', age, t(narrow ? 'glag.top.oldestShort' : 'glag.top.oldest'), { niveau: tone, valeurTestid: 'group-behind' }), reads(true)];

  // At a past date nothing is projected.
  if (at === undefined) items.push(catching(), margin());
  return { verdict: { niveau: tone, nom: tn('glag.top.late', total.late, { total: count(total.partitions) }), texte: said(undated(texte)) }, items };

  /** The hour `seconds` from now, or how far it is past a day. */
  function until(seconds: number): string {
    if (seconds > DAY) return t('glag.top.untilIn', { d: span(seconds) });
    const end = now + seconds;
    // Another day than that of the view: `when` then writes the date before the hour.
    return t(when(end, now) === hour(end) ? 'glag.top.untilAt' : 'glag.top.untilTomorrow', { time: hour(end) });
  }

  /** The state and the time are those of the server: the screen projects nothing. */
  function catching(): TopItem {
    const more = { valeurTestid: 'group-catchup' };
    const c = s.catchup;
    const bad = { ...more, niveau: tone };
    // The server judges the whole: the late partitions that fall further behind are counted with it.
    const out = story.late.filter((x) => keepsUp(x.read, x.produced) === false).length;
    switch (c?.state) {
      case 'keeping_pace': {
        if (out) return tile('catch', t('catchup.keepingPace'), tn('glag.top.except', out, { count: count(out) }), bad);
        return tile('catch', t('catchup.keepingPace'), t('catchup.keepingPaceShort'), { ...more, bulle: t('catchup.keepingPaceNote') });
      }
      case 'eta':
        if (c.eta_ms === undefined) break;
        return tile('catch', t('glag.top.drains'), t(narrow ? 'glag.top.upAtShort' : 'glag.top.upAt', { until: until(c.eta_ms / 1000) }), more);
      case 'stopped':
        return tile('catch', t('glag.top.never'), t('glag.top.readsNone'), bad);
      case 'never': {
        // Nearly all that is produced is read: the lag rises by these partitions alone.
        if (out && out < total.partitions && keepsUp(read, pair?.produced ?? null)) return tile('catch', t('glag.top.never'), tn('glag.top.because', out, { count: count(out) }), bad);
        const h = c.hypothesis;
        // « Reads less » is not said of a reading that is above what is produced.
        const why = r === 0 ? 'glag.top.readsNone' : r !== null && p !== null && r >= p ? 'glag.top.noTime' : narrow ? 'glag.top.readsLessShort' : 'glag.top.readsLess';
        if (!h) return tile('catch', t('glag.top.never'), t(why), { ...bad, ...(r === 0 ? {} : { bulle: t('catchup.noHabit') }) });
        const bulle = t('glag.top.hypothesis', { read: per(h.read_p95), produced: per(h.produced), topics: tn('glag.top.topics', h.topics ?? 1), days: tn('glag.top.days', h.days) });
        const libelle = h.eta_ms ? t(narrow ? 'glag.top.caughtShort' : 'glag.top.caught', { until: until(h.eta_ms / 1000), v: per(h.read_p95) }) : t('glag.top.evenAt', { v: per(h.read_p95) });
        return tile('catch', t('glag.top.never'), libelle, { ...bad, bulle });
      }
    }
    return tile('catch', null, t('glag.top.never'), more);
  }

  function margin(): TopItem {
    // What is deleted already is what matters then: there is no room left to say.
    const left = s.retention_left;
    if (left?.lost) {
      const lost = total.lost ?? s.lost ?? null;
      return tile('margin', n(lost), tn('glag.top.erased', many(lost)), { niveau: 'bad' });
    }
    const why = left?.reason && t(left.reason === 'compacted' ? 'glag.top.compacted' : left.reason === 'age_unknown' ? 'glag.top.ageUnknown' : 'glag.top.noRetention');
    let value: string | null = null;
    if (left?.ms !== undefined) {
      const seconds = left.ms / 1000, h = Math.floor(seconds / 3600);
      value = seconds < DAY ? span(seconds) : h % 24 ? span(h * 3600) : t('glag.top.wholeDays', { n: h / 24 });
    }
    const of = left?.topic && left.retention_ms !== undefined && left.retention_ms > 0 ? t('glag.top.marginOf', { topic: left.topic, ret: span(left.retention_ms / 1000) }) : '';
    const bulle = [of, left?.open ? t('glag.top.atMost') : '', left?.basis === 'size' ? t('glag.top.bySize') : left?.bytes_too ? t('glag.top.bytes') : ''].filter(Boolean).join(' ');
    return tile('margin', value, t(narrow ? 'glag.top.marginShort' : 'glag.top.margin'), bulle ? { bulle } : {}, why);
  }
}
