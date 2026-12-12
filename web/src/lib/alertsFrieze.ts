// The frieze of the alerts that go on (v34, NV-1): one line for each alert, a segment from its start to now that ends in an arrow (it is
// still open), and a link from the alert that caused another to the one it caused. Pure, the instant given; it imports nothing at run time
// (lib/alerts pulls the language, which needs the Svelte compiler): the spec reads it with no browser.
import type { FollowedAlert } from './api';

const HOUR = 3_600_000;
/** The periods of the foot, from the shortest: the first that holds the oldest alert is taken, the last one cuts what is older. */
export const FRIEZE_SPANS = [HOUR, 6 * HOUR, 24 * HOUR, 7 * 24 * HOUR, 15 * 24 * HOUR];

export interface FriezeRow {
  id: string;
  /** Where the segment starts and how wide it is, in % of the period; it always reaches the right edge (the alert is open). */
  left: number;
  width: number;
  /** The alert began before the period: the segment is cut on the left. */
  cutLeft: boolean;
  /** The source is mute: what the alert shows is frozen, the segment is hatched. */
  mute: boolean;
}

/** An alert and the one it caused: `from` and `to` are the indexes of their lines, `x` the % where the consequence began. */
export interface FriezeLink {
  from: number;
  to: number;
  x: number;
}

/** A graduation of the foot: its place in % and how long before now it is. */
export interface FriezeTick {
  pct: number;
  ago: number;
}

export interface Frieze {
  span: number;
  ticks: FriezeTick[];
  rows: FriezeRow[];
  links: FriezeLink[];
}

/** The shortest period that holds the oldest of the alerts (the longest when none does). */
export function friezeSpan(alerts: FollowedAlert[], now: number): number {
  const oldest = Math.max(0, ...alerts.map((a) => now - a.since));
  return FRIEZE_SPANS.find((s) => s >= oldest) ?? FRIEZE_SPANS[FRIEZE_SPANS.length - 1];
}

const clamp = (v: number) => Math.max(0, Math.min(100, v));

/** The lines in the order given. `span` is shared by several friezes (the groups of a long list); by default it is the one of these alerts. */
export function friezeOf(alerts: FollowedAlert[], now: number, mute: boolean, span: number = friezeSpan(alerts, now)): Frieze {
  const rows = alerts.map<FriezeRow>((a) => {
    const age = Math.max(0, now - a.since);
    // A segment keeps a visible width: an alert as young as now starts a little before the right edge.
    const left = Math.min(99.4, clamp(((span - age) / span) * 100));
    return { id: a.id, left, width: 100 - left, cutLeft: age > span, mute };
  });
  const at = new Map(alerts.map((a, i) => [a.id, i]));
  // A link is read from both ends (the consequence names its root, the root names its consequences); a pair counts once, and only when both lines are shown.
  const pairs = new Map<string, FriezeLink>();
  const add = (cause: string, effect: string) => {
    const [from, to] = [at.get(cause), at.get(effect)];
    if (from === undefined || to === undefined || from === to) return;
    pairs.set(`${cause}>${effect}`, { from, to, x: rows[to].left });
  };
  for (const a of alerts) {
    if (a.link) add(a.link.root, a.id);
    for (const l of a.linked ?? []) add(a.id, l.alert);
  }
  const ticks = [0, 25, 50, 75, 100].map((pct) => ({ pct, ago: Math.round(span * (1 - pct / 100)) }));
  return { span, ticks, rows, links: [...pairs.values()] };
}
