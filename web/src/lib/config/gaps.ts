// v34 D3 c14: the gap of each setting of a topic to its default, from the answer that `ConfigPanel` already receives. Pure: no DOM,
// no clock, no reading; the bars of the settings pane (TO-14) draw what it returns. The rule of "differs" is the one of `ConfigList`.
import type { ConfigAnswer, ConfigEntry } from '../api';

/** `same`: set, and equal to the default; `differs`: set, and not equal; `unknown`: set but Kafka told no default; `inherited`: not set on the object. */
export type GapKind = 'same' | 'differs' | 'unknown' | 'inherited';

export interface Gap {
  key: string;
  kind: GapKind;
  /** The value and the default, in the unit of their kind, when both are numbers. */
  value?: number;
  base?: number;
  /** value / base, when both are above zero: 2 is twice the default, 0.5 half of it. */
  ratio?: number;
}

const OWN = (source: string) => source === 'DYNAMIC_TOPIC_CONFIG';

const gap = (e: ConfigEntry, set: (source: string) => boolean): Gap => {
  const d = e.default;
  if (!set(e.source)) return { key: e.key, kind: 'inherited' };
  if (!d) return { key: e.key, kind: 'unknown' };
  const [a, b] = [e.readable, d.readable];
  const numbers = !!a && !!b && a.kind === b.kind && a.value !== undefined && b.value !== undefined;
  const differs = a && b && a.kind === b.kind && (a.value !== undefined || b.value !== undefined) ? a.value !== b.value || a.code !== b.code : d.value !== e.value;
  const g: Gap = { key: e.key, kind: differs ? 'differs' : 'same' };
  if (numbers && !a.code && !b.code) {
    g.value = a.value;
    g.base = b.value;
    if (a.value! > 0 && b.value! > 0) g.ratio = a.value! / b.value!;
  }
  return g;
};

/** The gaps of the settings of the answer: those that differ first, the widest first (by the distance of the ratio to 1, on a log scale), then the others by key. */
export function gaps(answer: Pick<ConfigAnswer, 'items'> | null | undefined, set: (source: string) => boolean = OWN): Gap[] {
  const reach = (g: Gap) => (g.ratio ? Math.abs(Math.log(g.ratio)) : 0);
  const order: Record<GapKind, number> = { differs: 0, unknown: 1, same: 2, inherited: 3 };
  return (answer?.items ?? []).map((e) => gap(e, set)).sort((x, y) => order[x.kind] - order[y.kind] || reach(y) - reach(x) || x.key.localeCompare(y.key));
}
