// What a tile of a connector shows, worked out from the connector of the list alone (no other reading).
import type { ConnectorItem } from './api/ecosystem';
import type { Niveau } from './frame.svelte';

export interface ConnectTile {
  niveau: Niveau;
  /** Its tasks by state, the trouble first; a state without task is left out. */
  segments: { state: string; count: number }[];
  type: 'source' | 'sink';
  /** The name, cut in the middle when it is longer than `max`; `cut` says whether it was. */
  name: { text: string; cut: boolean };
}

const ORDER = ['FAILED', 'UNASSIGNED', 'PAUSED', 'RESTARTING', 'RUNNING'];
const rank = (s: string) => {
  const i = ORDER.indexOf(s.toUpperCase());
  return i < 0 ? ORDER.length : i;
};

/** A name cut in the middle (head, an ellipsis, tail) so that its end, the part that tells versions apart, stays readable. */
export function middleCut(name: string, max = 24): { text: string; cut: boolean } {
  const chars = [...name];
  if (chars.length <= max || max < 3) return { text: name, cut: false };
  const keep = max - 1;
  const head = Math.ceil(keep / 2);
  return { text: chars.slice(0, head).join('') + '…' + chars.slice(chars.length - (keep - head)).join(''), cut: true };
}

export function connectTile(c: Pick<ConnectorItem, 'name' | 'type' | 'health' | 'task_states'>, max = 24): ConnectTile {
  const niveau: Niveau = c.health === 'FAILED' ? 'bad' : c.health === 'RUNNING' ? 'ok' : 'warn';
  const segments = Object.entries(c.task_states)
    .filter(([, n]) => n > 0)
    .map(([state, count]) => ({ state, count }))
    .sort((a, b) => rank(a.state) - rank(b.state) || a.state.localeCompare(b.state));
  return { niveau, segments, type: c.type, name: middleCut(c.name, max) };
}
