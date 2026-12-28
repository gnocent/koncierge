// What the column of the Health of a host says is to be done, and about what. Pure: no Svelte, no DOM, no clock.
import type { Lu } from '../address.ts';
import type { Disk, Facts } from './facts.ts';

/** The disk or the band the column details: what is chosen, the disks and the network being bands. */
export type Detail = { kind: 'none' } | { kind: 'mute' } | { kind: 'disk'; disk: Disk } | { kind: 'cpu' } | { kind: 'band'; band: 'kafka' | 'io' | 'net' };

export function detailOf(f: Facts, lu: Lu | null): Detail {
  if (f.none) return { kind: 'none' };
  if (f.mute && !(lu && 'disk' in lu)) return { kind: 'mute' };
  if (lu && 'disk' in lu) {
    const disk = f.disks.find((d) => d.item === lu.disk);
    if (disk) return { kind: 'disk', disk };
  }
  const band = lu && 'band' in lu ? lu.band : null;
  if (band === 'kafka' || band === 'io' || band === 'net') return { kind: 'band', band };
  if (band === 'cpu' || f.hot) return { kind: 'cpu' };
  const fullest = f.disks.filter((d) => d.used !== null).sort((a, b) => b.used! - a.used!)[0];
  return fullest ? { kind: 'disk', disk: fullest } : { kind: 'cpu' };
}

export type Todo =
  | { key: 'noneTodo' | 'muteTodo' | 'nothingUrgentDisk' | 'cpuCalm' | 'cpuUnknown' | 'unsaid' }
  | { key: 'cpuHot'; at: number }
  | { key: 'moveToNeighbour'; from: Disk; to: Disk }
  | { key: 'cutRetention'; disk: Disk };

/** The share taken in a day under which a disk is not filling: what the screen writes as taken. */
const GROWS = 0.004;

export function todoOf(f: Facts, d: Detail): Todo {
  if (d.kind === 'none') return { key: 'noneTodo' };
  if (d.kind === 'mute') return { key: 'muteTodo' };
  if (d.kind !== 'disk') {
    if (f.hot) return { key: 'cpuHot', at: f.hot.from };
    return { key: f.cpu?.now === null || f.mem?.now === null ? 'cpuUnknown' : 'cpuCalm' };
  }
  const { disk } = d;
  if (disk.level === null) return { key: 'unsaid' };
  if (disk.level === 'ok') return { key: disk.takenDay === null || disk.takenDay > GROWS || disk.fullAt ? 'unsaid' : 'nothingUrgentDisk' };
  // A neighbour is another disk of the same broker: replicas move between the directories of one broker only.
  const to = f.disks
    .filter((o) => o !== disk && o.level === 'ok' && o.brokers.some((b) => disk.brokers.includes(b)))
    .sort((a, b) => a.used! - b.used!)[0];
  return to ? { key: 'moveToNeighbour', from: disk, to } : { key: 'cutRetention', disk };
}
