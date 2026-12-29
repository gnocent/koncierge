// What a tile of the map says on each axis: its figure, the line under it, what a big tile adds, and the wash of its colour. Pure: the
// words are given; what is drawn at the foot of a tile is the drawing's. A figure that is not known is a dash, never 0.
import type { Tint } from '../../lib/groupDraw';
import { bytes, written } from '../../lib/format.ts';
import { count, DASH, kilo, per, span } from '../../lib/groupSay.ts';
import { RED_STATES } from '../../lib/topicState.ts';
import { FAR, FLOOR, THRESHOLD } from '../../lib/usual.ts';
import { estimated } from '../../lib/volume.ts';
import type { Axis } from './address.ts';
import type { TopicFact, Words } from './top.ts';

export type SaysAxis = Exclude<Axis, 'split' | 'batches'>;

export type SaidFact = TopicFact & { bytes_rate?: number; mean_size?: number; lag?: number; purge_rate?: number; retention_set_ms?: number; retention_kept_ms?: number; retention_by?: string };

export interface Said {
  big: string;
  /** For a tile too narrow for `big`. */
  short: string;
  level?: 'bad' | 'warn' | 'ok' | 'mute';
  under: { tone: 'bad' | 'warn' | 'mute'; long: string; short: string; /** The age alone, for a tile where `short` does not hold. */ tiny?: string; /** A name: it may be cut in its middle where a figure may not. */ name?: boolean };
  /** The lines that only a big tile has room for. */
  more: string[];
  wash?: { tint: Tint; k: number };
}

/** A logarithmic scale of four decades under the greatest; nothing for nothing. */
export const shade = (v: number | undefined, most: number): number => (v !== undefined && v > 0 && most > 0 ? Math.max(0.1, Math.min(1, 1 + Math.log10(v / most) / 4)) : 0);

/** The greatest rates of the map: the scale of its washes. */
export function mostOf(rows: SaidFact[]): { rate: number; read: number } {
  return rows.reduce((a, r) => ({ rate: Math.max(a.rate, r.rate ?? 0), read: Math.max(a.read, r.read ?? 0) }), { rate: 0, read: 0 });
}

const speed = (v: number | undefined) => (v === undefined ? DASH : v >= 1e4 ? kilo(v) : per(v));
const DAY = 86400;
/** Beyond ten years the retention is said to keep all. */
const FOREVER = DAY * 3650;

/** The states that the server takes before « unmeasured »: they do not say that the readers are known. */
const BEFORE_UNMEASURED: SaidFact['state'][] = ['offline', 'under_min_isr', 'under_replicated', 'watch'];

/** A group did not answer or has no position: whether anybody reads the topic is not known. Under a state that comes first,
 *  `no_reader` says it: the server leaves it out when it does not know. */
export const readersUnknown = (r: SaidFact): boolean => !r.live_readers && (r.state === 'unmeasured' || (r.no_reader === undefined && BEFORE_UNMEASURED.includes(r.state)));

/** The topics at fault of a family: « late » only when they all are. */
export function redSaid(topics: SaidFact[]): { n: number; key: 'late' | 'act' } {
  const red = topics.filter((r) => RED_STATES.includes(r.state));
  return { n: red.length, key: red.every((r) => r.state === 'late' || r.state === 'abandoned') ? 'late' : 'act' };
}

/** A sum over the topics of a family, and whether one of them is missing from it. */
export function familySum(topics: SaidFact[], of: 'produced' | 'read' | 'size'): { v: number | undefined; partial: boolean } {
  const got = (r: SaidFact) => (of === 'produced' ? r.rate : of === 'read' ? r.read : r.bytes);
  const missing = (r: SaidFact) => (of === 'read' ? !!r.read_partial || (r.read === undefined && (!!r.live_readers || readersUnknown(r))) : got(r) === undefined);
  const known = topics.flatMap((r) => got(r) ?? []);
  return { v: known.length ? known.reduce((a, b) => a + b, 0) : undefined, partial: of !== 'size' && topics.some(missing) };
}

/** The time a topic keeps: what was really kept when its size erases first. */
const keptMs = (r: SaidFact) => (r.retention_by === 'size' || r.retention_by === 'size_soon' ? r.retention_kept_ms : r.retention_set_ms);
const bySize = (r: SaidFact) => (r.retention_by === 'size' || r.retention_by === 'size_soon') && r.retention_kept_ms !== undefined;

/** What the retention of a topic keeps, and how far back its oldest unread message is; null without a delay after which it erases. */
export function keptWindow(r: SaidFact): { set: number; behind: number; share: number; late: boolean; lost: boolean; about?: true } | null {
  const set = (keptMs(r) ?? 0) / 1000;
  if (!set || set > FOREVER || r.retention_by === 'compacted') return null;
  // Only a live reader has something left to lose.
  const behind = r.reader && !r.reader.stopped ? (r.reader.age_s ?? 0) : 0;
  return { set, behind, share: Math.min(1, behind / set), late: behind >= 60, lost: !!r.erased, ...(bySize(r) ? { about: true as const } : {}) };
}

export function says(r: SaidFact, axis: SaysAxis, ctx: { most: { rate: number; read: number }; usual?: { now: number; value: number }; words: Words }): Said {
  const { t, tn } = ctx.words;
  const age = r.reader?.age_s;
  const live = r.live_readers ?? 0;
  const msg = (v: number | undefined) => (v === undefined ? t('tboard.tile.unmeasured') : t('tboard.top.rate', { v: speed(v) }));
  const least = (v: number | undefined) => (r.read_partial && v !== undefined ? t('tboard.atLeast', { v: msg(v) }) : msg(v));
  const rateMsg = r.rate_partial && r.rate !== undefined ? t('tboard.atLeast', { v: msg(r.rate) }) : msg(r.rate);
  const produced = r.rate === undefined ? msg(r.rate) : r.rate_partial ? t('tboard.atLeast', { v: t('tboard.tile.produced', { v: speed(r.rate) }) }) : t('tboard.tile.produced', { v: speed(r.rate) });
  const size = r.bytes === undefined ? DASH : `${r.size_partial ? '≥ ' : ''}${bytes(r.bytes)}`;

  const health = (): string => {
    const total = count(r.partitions);
    for (const [n, key] of [[r.offline, 'offlineOf'], [r.under_min_isr, 'belowOf'], [r.under_replicated, 'urOf']] as const)
      if (n) return tn(`tboard.tile.${key}`, n, { n: count(n), total });
    return tn('tboard.tile.sound', r.partitions, { n: total });
  };
  const readBy = live ? tn('tboard.tile.readBy', live, { n: count(live) }) : t(readersUnknown(r) ? 'tboard.tile.unmeasured' : r.reader ? 'tboard.tile.noneLeft' : 'tboard.tile.nobody');

  const mute = (long: string, short: string) => ({ tone: 'mute' as const, long, short });
  // Less than a minute behind and yet to watch: what is wrong is that the lag grows.
  const growing = r.state === 'watch' && live > 0 && !!age && age < 60;
  const grows = () => ({ tone: 'warn' as const, long: t('tboard.tile.growing'), short: t('tboard.tile.growingShort') });
  const sick = (): Said['under'] | undefined => {
    const bad = (long: string, short: string) => ({ tone: 'bad' as const, long, short });
    const warn = (long: string, short: string) => ({ tone: 'warn' as const, long, short });
    const behind = () => t('tboard.tile.behind', { age: span(age) });
    switch (r.state) {
      case 'late':
        return age === undefined ? bad(t('tboard.state.late'), t('tboard.state.late')) : { ...bad(t('tboard.tile.readBehind', { age: span(age) }), behind()), tiny: span(age) };
      case 'abandoned':
        return bad(age === undefined ? t('tboard.tile.noneLeft') : t('tboard.tile.unreadSince', { age: span(age) }), t('tboard.tile.dropped'));
      case 'offline':
        return bad(health(), t('tboard.tile.offline'));
      case 'under_min_isr':
        return bad(health(), t('tboard.tile.belowIsr'));
      case 'under_replicated':
        return warn(health(), t('tboard.tile.underReplicated'));
      case 'watch':
        if (growing) return grows();
        return age ? warn(behind(), span(age)) : warn(t('tboard.state.watch'), t('tboard.state.watch'));
      case 'no_reader':
        return mute(t('tboard.tile.noReader'), t('tboard.tile.noReader'));
    }
    return undefined;
  };

  switch (axis) {
    case 'size':
      return { big: size, short: size, under: sick() ?? mute(produced, rateMsg), more: [produced, health(), readBy], wash: { tint: 'produced', k: shade(r.rate, ctx.most.rate) } };
    case 'produced': {
      const u = ctx.usual;
      const k = u?.value ? u.now / u.value - 1 : undefined;
      // Two figures under the floor are not compared, as everywhere (lib/usual.ts).
      const small = !!u && Math.max(u.now, u.value) < FLOOR;
      const signed = k === undefined ? '' : `${k > 0 ? '+' : '−'}${Math.round(Math.abs(k) * 100)} %`;
      const far = k !== undefined && !small && k * 100 > FAR ? count(Math.round(1 + k)) : '';
      const usual =
        far ? mute(t('tboard.tile.timesUsual', { x: far }), `× ${far}`) : k === undefined ? mute(produced, rateMsg) : !small && Math.round(Math.abs(k) * 100) >= THRESHOLD ? mute(t('tboard.tile.ofUsual', { p: signed }), signed) : mute(t('tboard.tile.usual'), t('tboard.tile.usualShort'));
      return { big: rateMsg, short: r.rate_partial && r.rate !== undefined ? `≥ ${speed(r.rate)}` : speed(r.rate), under: sick() ?? usual, more: [r.bytes_rate === undefined ? size : estimated(r.bytes_rate, r.rate_partial), health(), readBy], wash: { tint: 'produced', k: shade(r.rate, ctx.most.rate) } };
    }
    case 'read': {
      const none = t(readersUnknown(r) ? 'tboard.tile.unmeasured' : 'tboard.tile.none');
      const times = r.read !== undefined && r.rate ? r.read / r.rate : undefined;
      const read = times === undefined ? '' : t('tboard.tile.times', { v: written(times, times >= 10 ? 0 : 1) });
      return { big: live ? least(r.read) : none, short: live ? speed(r.read) : readersUnknown(r) ? DASH : none, under: sick() ?? mute(read, read), more: [readBy, produced, health()], wash: { tint: 'read', k: shade(r.read, ctx.most.read) } };
    }
    case 'lag': {
      const level = !r.reader ? 'mute' : age === undefined ? 'mute' : growing ? 'warn' : age < 60 ? 'ok' : age < 300 ? 'warn' : 'bad';
      const blind = !r.reader && readersUnknown(r);
      const big = blind ? t('tboard.tile.unmeasured') : !r.reader ? t('tboard.tile.noReader') : age === undefined ? DASH : age < 60 && !growing ? t('tboard.tile.onTime') : span(age);
      const group = r.reader?.group;
      return {
        big,
        short: r.reader ? big : blind ? DASH : t('tboard.tile.noReader'),
        level,
        under: growing ? grows() : group ? { ...mute(group, group.replace(/-consumer$/, '')), name: true } : mute(health(), ''),
        more: [t('tboard.tile.unread', { n: r.reader ? kilo(r.lag ?? 0) : DASH }), readBy, health()],
        wash: r.reader && age !== undefined && age < 60 && !growing ? { tint: 'ok', k: 0.4 } : undefined,
      };
    }
    case 'retention': {
      const set = (keptMs(r) ?? 0) / 1000;
      const compacted = r.retention_by === 'compacted';
      // « No limit » is a verdict that was read; a time that is not there is a dash.
      const unread = r.retention_by === 'unknown' || (!r.retention_by && !set);
      const big = compacted ? t('tboard.tile.compacted') : r.retention_by === 'unlimited' || set > FOREVER ? t('tboard.tile.noLimit') : unread || !set ? DASH : bySize(r) ? `≈ ${span(set)}` : span(set);
      const under = r.erased
        ? { tone: 'bad' as const, long: t('tboard.tile.erased'), short: t('tboard.tile.erasedShort') }
        : r.at_risk && r.erased_in_ms !== undefined && r.state !== 'abandoned'
          ? { tone: 'bad' as const, long: t('tboard.tile.erasedIn', { d: span(r.erased_in_ms / 1000) }), short: span(r.erased_in_ms / 1000) }
          : r.state === 'abandoned'
            ? { tone: 'bad' as const, long: t('tboard.tile.dropped'), short: t('tboard.tile.dropped') }
            : compacted
              ? mute(t('tboard.tile.perKey'), t('tboard.tile.perKeyShort'))
              : r.retention_by === 'not_yet'
                ? mute(t('tboard.tile.notYet'), t('tboard.tile.notYetShort'))
                : unread
                  ? mute(t('tboard.tile.unmeasured'), t('tboard.tile.unmeasured'))
                  : mute(t('tboard.tile.full'), t('tboard.tile.full'));
      return { big, short: big, under, more: [size, t('tboard.tile.purged', { v: speed(r.purge_rate) }), health()], wash: { tint: 'kept', k: compacted ? 0.1 : Math.min(1, 0.15 + set / (30 * DAY)) } };
    }
  }
}
