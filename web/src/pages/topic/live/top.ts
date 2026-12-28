// The verdict and the figures at the head of the Activity tab of a topic. Pure: the words are given. A figure that is not known is a
// dash with its reason; nothing is « as usual » or « up to date » without the measure that says it.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { UsualFigure } from '../../../lib/api/flow';
import { bytes, duration, pct } from '../../../lib/format.ts';
import { DASH, kilo, list, part, per, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { TopicStateCode } from '../../../lib/topicState.ts';
import { DAYS_MIN, DAYS_NEEDED, FAR, FLOOR, deviation, pctSign } from '../../../lib/usual.ts';
import { halted, keptSince, type kept, type partitions, type readers } from './facts.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href'>;

export function topline({ over, volume, weight, rate, usual, state, offline = 0, mute, parts, read, store, stoppedAt, now, at, period, words: { t, tn } }: {
  /** Msg/s produced; null: not measured. */
  rate: number | null;
  /** Over which time each rate is computed, in words. */
  over?: { made?: string; read?: string };
  /** The bytes per second of what is produced, with what they are made of; or why there are none. */
  volume?: string;
  /** A rate of its messages in bytes, in words; absent when their size is not known. */
  weight?: (rate: number, floor?: boolean) => string;
  usual?: UsualFigure;
  /** The state of the topic, live only. */
  state?: TopicStateCode;
  /** Its partitions with no leader, live only. */
  offline?: number;
  /** When the cluster was last read, ms, if it cannot be reached. */
  mute?: number;
  parts: ReturnType<typeof partitions>;
  read: ReturnType<typeof readers>;
  store: ReturnType<typeof kept>;
  /** When the stopped reader last advanced, ms. */
  stoppedAt?: number;
  /** The date of the view, ms. */
  now: number;
  /** Set when the view is at a past date. */
  at?: number;
  /** The window, ms. */
  period: number;
  words: Words;
}): { verdict: Verdict; items: TopItem[] } {
  const past = at !== undefined;
  const all = read?.all ?? [];
  const habit = !past && usual?.value !== undefined && usual.now !== undefined ? { value: usual.value, now: usual.now } : null;
  // Under the floor of lib/usual.ts, two small figures are not compared: twice nearly nothing is still nearly nothing.
  const off = !!habit && Math.max(habit.now, habit.value) >= FLOOR && (habit.now >= 2 * habit.value || habit.now <= habit.value / 2);
  // Between the usual and twice or half of it, the rule of every screen (lib/usual.ts): 25 % away is not « as usual ».
  const gap = habit ? deviation(usual) : undefined;
  const beyond = gap?.state === 'pct' ? gap.pct : 0;
  // Past +900 % a percentage is hard to read: a multiple, as in the pill of the lists.
  const far = beyond > FAR ? `× ${Math.round(1 + beyond / 100)}` : `${pctSign(beyond)}${Math.abs(beyond)}\u00a0%`;
  const undated = all.some((r) => r.age === null);
  const late = all.find((r) => r.late && !r.stopped);
  // The server says a replication state before « late » and « abandoned »: the readers then say it themselves.
  const hidden = state === 'offline' || state === 'under_min_isr' || state === 'under_replicated' || state === 'unmeasured';
  const stopped = all.find(halted);
  // Stopped with something left to read, while others read: the state of the topic stays theirs, and the words say it.
  const halts = all.filter(halted);
  const aside = halts.length ? tn('tlive.top.halted', halts.length, { group: halts[0].group }) : undefined;
  const isStopped = past ? !!stopped : state === 'abandoned' || (hidden && !!stopped && all.every((r) => r.stopped));
  const since = stoppedAt === undefined ? t('tlive.top.sinceUnknown') : t('tlive.top.since', { time: when(stoppedAt / 1000, now / 1000) });
  // The same sentence as on the page of a consumer group: how many days there are, how many it takes.
  const why = !usual?.reason ? undefined
    : usual.reason === 'short_history' ? t('usual.head.unknown.history', { age: tn('unit.days', usual.age_days ?? 0), need: DAYS_NEEDED })
    : t('usual.head.unknown.days', { days: usual.days, need: DAYS_MIN });
  const say = (niveau: Verdict['niveau'], nom: string, texte: string, bulle?: string): Verdict => ({ niveau, nom, texte, ...(bulle ? { bulle } : {}) });

  const verdict = (): Verdict => {
    const then = t('tlive.top.past');
    if (mute !== undefined) return say('warn', t('tlive.top.unreachable'), t('tlive.top.lastRead', { time: when(mute / 1000, now / 1000) }));
    if (!past && offline) return say('bad', tn('tlive.top.offline', offline), t('tlive.top.offlineWhy'));
    if (!past && state === 'under_min_isr') return say('bad', t('tlive.top.refuses'), t('tlive.top.refusesWhy'));
    if (isStopped) return say('bad', t(past ? 'tlive.top.wasStopped' : 'tlive.top.stopped'), since);
    if (past) {
      if (read === null) return say('mute', t('tlive.top.unread'), then);
      if (late) return say('bad', t('tlive.top.late'), then);
      if (!all.length) return say('mute', t('tlive.top.noReader'), then);
      return undated ? say('mute', t('tlive.top.unmeasured'), then) : say('note', t('tlive.top.upToDate'), then);
    }
    if (state === 'late' || (hidden && late)) {
      const behind = all.filter((r) => r.late && !r.stopped).length;
      // With a usual of nothing there is no percentage, and what is written is not « as usual » for that.
      const more = beyond || (off ? habit!.now - habit!.value : 0);
      return say('bad', t('tlive.top.late'), habit ? t(more > 0 ? 'tlive.top.producedMore' : more < 0 ? 'tlive.top.producedLess' : 'tlive.top.producedUsual') : behind ? tn('tlive.top.lateOf', behind, { total: all.length }) : t('tlive.top.producedHour'));
    }
    if (!habit) return say('mute', t('tlive.top.noUsual'), aside ?? (usual?.reason === 'few_days' ? tn('tlive.top.usualFew', DAYS_MIN, { need: DAYS_NEEDED }) : tn('tlive.top.usualShort', DAYS_NEEDED)), why);
    if (off) return say('warn', t('tlive.top.off'), beyond ? t('tlive.top.gap', { gap: far }) : t('tlive.top.producedHour'));
    if (beyond) return say('note', t(beyond > 0 ? 'tlive.top.above' : 'tlive.top.below'), aside ?? t('tlive.top.gap', { gap: far }));
    return say('note', t('tlive.top.usual'), aside ?? t(all.length && !undated ? 'tlive.top.producedAndRead' : 'tlive.top.producedHour'));
  };

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `topic-live-${id}`, libelle, valeur: valeur ?? DASH, ...more, ...(valeur === null ? { indisponible: true } : {}),
  });

  const made = (): TopItem => {
    const value = rate === null ? null : t('tlive.top.msg', { rate: per(rate) });
    const label = rate === null ? t('tlive.top.rateUnknown') : past ? t('tlive.top.made') : habit ? t('tlive.top.madeUsual', { usual: per(habit.value) }) : t('tlive.top.madeBefore');
    const bulle = [why, rate === null ? undefined : over?.made, volume].filter(Boolean).join(' · ');
    return tile('produced', value, label, bulle ? { bulle } : {});
  };
  const reading = (): TopItem[] => {
    const window = (bytes?: string): Partial<TopItem> => ({ ...(bytes || over?.read ? { bulle: [bytes, over?.read].filter(Boolean).join(' · ') } : {}) });
    if (read === null) return [tile('read', null, t('tlive.top.unread'))];
    if (!all.length) return [tile('read', t('tlive.top.noReaderValue'), t('tlive.top.noReading'))];
    const total = read.read.total;
    const sum = total === null ? null : t(read.read.atLeast ? 'tlive.top.atLeast' : 'tlive.top.msg', { rate: per(total) });
    if (late) {
      const lag = tile('lag', late.ageFloor ? t('tlive.flow.atLeast', { v: duration(late.age!) }) : duration(late.age!), late.group, { niveau: 'bad' });
      // A share of what is produced only when every reading is measured.
      if (read.read.atLeast || total === null || !rate) return [lag, tile('read', sum, total === null ? t('tlive.top.rateUnknown') : t('tlive.top.read'), total === null ? {} : window(weight?.(total, read.read.atLeast)))];
      return [lag, tile('read', late.rate === null ? null : t('tlive.top.share', { part: pct((100 * late.rate) / rate) }), late.rate === null ? t('tlive.top.rateUnknown') : t('tlive.top.shareOf', { read: per(late.rate, rate), made: per(rate) }), { ...(late.rate === null ? {} : window(weight && t('vol.paced', { read: weight(late.rate), produced: weight(rate) }))), ...(late.rate !== null && late.rate < rate ? { niveau: 'bad' as const } : {}) })];
    }
    const label = total === null ? t('tlive.top.rateUnknown') : t(undated ? 'tlive.top.lagUnknown' : all.some((r) => r.stopped) ? 'tlive.top.read' : 'tlive.top.readUpToDate');
    return [tile('read', sum, label, total === null ? {} : window(weight?.(total, read.read.atLeast)))];
  };
  const spread = (): TopItem => {
    const n = parts.rows.length;
    const known = parts.rows.map((r) => r.now).filter((v): v is number => v !== null);
    const help = (bytes?: string): Partial<TopItem> => ({ bulle: [bytes, t('tlive.top.partitionsHelp'), over?.made].filter(Boolean).join(' · ') });
    if (parts.hot.length && parts.share !== null) return tile('partitions', t('tlive.top.hot', { part: part(parts.share, 1), hot: parts.hot.length }), tn('tlive.top.hotLabel', n, { list: list(parts.hot.map((p) => `p${p.partition}`)) }), help());
    if (!n || known.length < n) return tile('partitions', null, t('tlive.top.partitions'));
    const most = Math.max(...known);
    // Nobody judged (a past date, the axis not there): the count, without saying they are alike.
    if (past || !parts.judged) return tile('partitions', String(n), t('tlive.top.partitions'));
    return tile('partitions', tn('tlive.top.even', n), t('tlive.top.evenLabel', { lo: per(Math.min(...known), most), hi: per(most) }), help(weight && t('vol.between', { lo: weight(Math.min(...known)), hi: weight(most) })));
  };
  const size = (): TopItem => {
    if (past) return tile('kept', null, t('tlive.top.live'), { bulle: `${t('tlive.top.kept')} · ${t('tlive.top.live')}` });
    if (store.delta === null) return tile('kept', null, t('tlive.top.kept'));
    const label = keptSince(store.since, now, period) !== undefined ? t('tlive.top.keptSince', { time: when(store.since! / 1000, now / 1000) }) : t('tlive.top.keptOver', { span: period <= 48 * 3_600_000 ? t('tlive.top.hours', { n: Math.round(period / 3_600_000) }) : duration(period) });
    return tile('kept', `${store.delta < 0 ? '−' : '+'}${bytes(Math.abs(store.delta))}`, label);
  };

  const items = isStopped
    ? [
        tile('silent', stoppedAt === undefined ? null : duration(now - stoppedAt), t('tlive.top.silent'), { niveau: 'bad' }),
        tile('lost', stopped?.lost === undefined || stopped?.lost === null ? null : t('tlive.top.lost', { count: kilo(stopped.lost) }), t('tlive.top.lostLabel'), { niveau: 'bad' }),
        made(), spread(), size(),
      ]
    : [made(), ...reading(), spread(), size()];
  return { verdict: verdict(), items };
}
