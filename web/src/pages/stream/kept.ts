// The geometry of the state a Streams application keeps, in px: its stores, a barrel a copy while they are few, an area each by step past
// that, then what an instance would read again. Pure: no Svelte, no DOM, no word, no clock. A size or a number of copies not known is null.
import type { StreamApp } from '../../lib/api/ecosystem';

/** Up to this many stores, barrels. */
export const BARRELS_MAX = 6;
/** Lines of instances under the drawing. */
export const SEATS_MAX = 4;
const TOP = 44;

export interface Store { name: string; changelog: string; step: number; approx: boolean; bytes: number | null; copies: number | null; part: number | null }
/** A barrel of a copy, or the outline of one that is missing. */
export interface Copy { x: number; base: number; h: number; missing: boolean }
export interface Stack extends Store { x: number; base: number; w: number; bw: number; copiesAt: Copy[] }
export interface Tile extends Store { x: number; y: number; w: number; h: number }
export interface Group { step: number; x: number; w: number; foot: number; single: string[] }
export interface Seat { id: string; host: string; y: number; w: number | null; bytes: number | null; time: { lo_ms: number; hi_ms: number } | null }
export interface Kept {
  width: number; height: number; big: boolean; split: number;
  stores: number; total: number | null; /** Some sizes are missing from the total. */ partial: boolean; disks: number | null;
  stacks: Stack[]; groups: Group[]; tiles: Tile[];
  /** `blind`: no part of any instance is known, one sentence says it for all. */
  seats: Seat[]; others: number; /** The most one of the others reads again, null when one of them is not measured. */ othersMost: number | null; othersUnread: number; blind: boolean; bar: { a: number; b: number };
}

/** What the restorations seen say when no part is known: one kept or open was measured, only the part is missing. */
export function seenRestores(app: StreamApp): 'past' | 'unread' | 'part' | number {
  if (!app.live) return 'past';
  const list = app.restores;
  if (!list) return 'unread';
  return list.some((r) => r.verdict === 'kept' || r.verdict === 'open') ? 'part' : list.length;
}

export function kept({ app, width, height }: { app: StreamApp; width: number; height: number }): Kept {
  const narrow = width < 1131;
  const W = Math.max(900, width);
  const state = app.kept_state;
  const raw = app.stores.map((s) => {
    const k = state?.stores.find((x) => x.changelog === s.changelog);
    return { name: s.name, changelog: s.changelog, step: s.subtopology, approx: s.approx, bytes: k?.bytes ?? null, copies: k?.copies ?? null };
  });
  const most = Math.max(1, ...raw.map((s) => s.bytes ?? 0));
  const byWeight = (a: { bytes: number | null }, b: { bytes: number | null }) => (b.bytes ?? -1) - (a.bytes ?? -1);
  const stores: Store[] = raw.map((s) => ({ ...s, part: s.bytes === null ? null : s.bytes / most })).sort(byWeight);
  const big = stores.length <= BARRELS_MAX;

  const items = app.instances?.items ?? [];
  const shares = state?.by_instance ?? [];
  // The heaviest first, the parts not measured last.
  const part = new Map(shares.map((b) => [b.id, b.ceil]));
  const ranked = [...items].sort((a, b) => (part.get(b.id) ?? -1) - (part.get(a.id) ?? -1));
  const lines = ranked.slice(0, SEATS_MAX);
  const rest = ranked.slice(SEATS_MAX);
  const othersUnread = rest.filter((i) => !part.has(i.id)).length;
  const blind = lines.length > 0 && !lines.some((i) => shares.some((b) => b.id === i.id));
  const room = lines.length && !blind ? lines.length * 38 : 24;
  const split = big ? 306 : Math.max(240, height - room - 80);

  const stacks: Stack[] = [];
  const groups: Group[] = [];
  const tiles: Tile[] = [];
  if (big) {
    const w = Math.min(260, (W - 28) / Math.max(1, stores.length));
    const bw = Math.min(64, w / 3.3);
    stores.forEach((s, i) => {
      const x = 14 + i * w, base = TOP + 176;
      // A barrel a copy; one is missing only on a store flagged of one copy, up to the number proposed. Not known: one barrel.
      const flag = s.copies === 1 ? app.checks?.find((c) => c.check === 'one_copy' && c.topic === s.changelog) : undefined;
      const slots = Math.max(s.copies ?? 1, flag?.copies ?? 0);
      const step = bw * Math.min(0.62, 1.86 / Math.max(1, slots - 1));
      // The back ones first, so the front one covers them.
      const copiesAt = Array.from({ length: slots }, (_, k) => k).reverse()
        .map((k) => ({ x: x + 8 + k * step, base: base - k * 9, h: 158 - k * 9, missing: s.copies !== null && k >= s.copies }));
      stacks.push({ ...s, x: x + 8, base, w: w - 18, bw, copiesAt });
    });
  } else {
    const known = stores.filter((s) => s.bytes !== null);
    // A size not known takes the mean one, hatched.
    const mean = known.length ? known.reduce((n, s) => n + s.bytes!, 0) / known.length || 1 : 1;
    const weigh = (s: Store) => s.bytes ?? mean;
    const of = [...new Set(stores.map((s) => s.step))]
      .map((step) => { const l = stores.filter((s) => s.step === step); return { step, l, v: l.reduce((n, s) => n + weigh(s), 0) }; })
      .sort((a, b) => b.v - a.v || a.step - b.step);
    const total = of.reduce((n, g) => n + g.v, 0) || 1;
    const spare = W - 28 - 14 * of.length;
    const h0 = split - TOP - 58;
    let x = 14;
    for (const g of of) {
      const w = 14 + (spare * g.v) / total;
      let y = TOP + 24;
      for (const s of g.l) {
        const h = (h0 * weigh(s)) / (g.v || 1);
        tiles.push({ ...s, x: x + 1.5, y: y + 1.5, w: w - 3, h: Math.max(2, h - 3) });
        y += h;
      }
      groups.push({ step: g.step, x, w, foot: y, single: g.l.filter((s) => s.copies === 1).map((s) => s.name) });
      x += w;
    }
  }

  const bar = { a: narrow ? 220 : 250, b: W - (narrow ? 330 : 420) };
  const heaviest = Math.max(1, ...shares.map((b) => b.ceil));
  const seats: Seat[] = lines.map((item, i) => {
    const share = shares.find((b) => b.id === item.id);
    const e = app.live ? app.estimates?.find((x) => x.id === item.id && x.known) : undefined;
    // Its part not known: the bar says an even one, hatched.
    const guess = state?.total != null ? state.total / items.length : null;
    const value = share?.ceil ?? guess;
    return {
      id: item.id, host: item.host, y: split + 34 + i * 38 + 19,
      bytes: share?.ceil ?? null,
      w: value === null ? null : Math.min(bar.b - bar.a, Math.max(2, ((bar.b - bar.a) * value) / (shares.length ? heaviest : Math.max(1, value)))),
      time: e?.min_ms !== undefined && e.max_ms !== undefined ? { lo_ms: e.min_ms, hi_ms: e.max_ms } : null,
    };
  });

  const exact = stores.length && stores.every((s) => s.bytes !== null && s.copies !== null);
  return {
    width: W, height: split + 34 + room + 16, big, split,
    stores: stores.length, total: state?.total ?? null, partial: state?.complete === false, disks: exact ? stores.reduce((n, s) => n + s.bytes! * s.copies!, 0) : null,
    stacks, groups, tiles, seats, others: blind ? 0 : rest.length, othersMost: rest.length && !othersUnread ? Math.max(...rest.map((i) => part.get(i.id)!)) : null, othersUnread, blind, bar,
  };
}
