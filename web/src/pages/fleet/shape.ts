// The fullest disk of a cluster and the runs of its health band. Pure: numbers only.
import type { FleetLevelSlot, FleetTopology } from '../../lib/api/home';

/** The share used (0 to 100) of the fullest disk of a cluster, on the brokers that are online and whose disk is known; null when none is. */
export function fullest(t?: FleetTopology): number | null {
  const all = t?.racks.flatMap((r) => r.hosts.flatMap((h) => h.brokers.flatMap((b) => (b.disk === undefined || b.online === false ? [] : [b.disk])))) ?? [];
  return all.length ? Math.max(...all) : null;
}

export type BandTone = 'bad' | 'warn' | 'ok' | 'none';
const tone = (s: FleetLevelSlot): BandTone => (s.no_history ? 'none' : s.level === 'high' || s.level === 'unreachable' ? 'bad' : s.level === 'medium' ? 'warn' : 'ok');

/** The health band: the slots of one tone in a row are one run; `none` (no history) is hatched. */
export function runs(slots: FleetLevelSlot[], x: number, w: number): { x: number; w: number; tone: BandTone }[] {
  const cell = w / slots.length;
  const out: { x: number; w: number; tone: BandTone }[] = [];
  slots.forEach((s, i) => {
    const t = tone(s), last = out[out.length - 1];
    if (last?.tone === t) last.w = x + (i + 1) * cell - last.x;
    else out.push({ x: x + i * cell, w: cell, tone: t });
  });
  return out;
}
