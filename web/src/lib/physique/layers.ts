// v34 P1 a9: the layers of the map of the home, as pure data (no clock, no format, no store, no rune: the spec plays it outside the browser).
// A layer is a value for each broker, a label (the key of the catalogue `phys.`), a unit and a scale. The tile and the legend only draw it, so
// another screen can bring its own layer (the reassignments, r6b) without touching the map: it builds a `Layer` and hands it over.

/** What a layer measures the value in: bytes per second, a share from 0 to 1, a count, requests per second. */
export type LayerUnit = 'bytes_per_s' | 'share' | 'count' | 'requests_per_s';

/** Why a layer cannot be drawn: it needs agents the cluster does not read, or nobody has the figure. */
export type LayerOff = 'agents' | 'no_data';

/** One broker, as the layers read it (the figures of `BrokerFigures`, plus the two that come from elsewhere). */
export interface LayerBroker {
  id: number;
  /** In the metadata and answering: the others have no value and do not count in the scale. */
  online: boolean;
  leaders: number;
  /** Share of the disk used, 0 to 1; null when unknown. */
  disk: number | null;
  /** Bytes per second sent out (read), null when not known. */
  read: number | null;
  readEstimated?: boolean;
  /** Bytes per second replicated to the followers, deduced from the placement (a16); absent while the server does not say it. */
  replicated?: number | null;
  /** Requests per second, from the agents only. */
  requests?: number | null;
}

/** What the layers need to know of the view. */
export interface LayerContext {
  /** The cluster reads agents. */
  agents: boolean;
}

export interface Layer {
  id: string;
  /** The key of the label in the catalogue. */
  label: string;
  unit: LayerUnit;
  /** The values are deduced or estimated, not measured: the tile and the legend write « ≈ ». */
  approx: boolean;
  /** The value of each broker; null for a broker without one. */
  values: Map<number, number | null>;
  /** The value that fills the whole width of a mark (0 excluded: 1 when nobody has a value above 0). */
  scale: number;
  /** The broker with the highest value, when that value is above 0: the tile that is marked. */
  top: number | null;
  /** Set when the layer cannot be drawn, with the key of the reason in the catalogue; the values are empty then. */
  off?: LayerOff;
  offReason?: string;
}

export const LAYER_IDS = ['flow', 'disk', 'leaders', 'replication', 'requests'] as const;
export type LayerId = (typeof LAYER_IDS)[number];
export const DEFAULT_LAYER: LayerId = 'flow';

/** The layer an address names (`layer`); the default one for anything else. */
export const layerIdOf = (v: string | null | undefined): LayerId => LAYER_IDS.find((l) => l === v) ?? DEFAULT_LAYER;

interface Spec {
  unit: LayerUnit;
  approx: (bs: LayerBroker[]) => boolean;
  value: (b: LayerBroker) => number | null | undefined;
  /** A fixed scale (a share is on 0 to 1); else the highest value. */
  scale?: number;
  /** Set when the layer cannot be drawn at all. */
  off?: (ctx: LayerContext) => LayerOff | undefined;
}

const SPECS: Record<LayerId, Spec> = {
  flow: { unit: 'bytes_per_s', approx: (bs) => bs.some((b) => b.online && b.read !== null && !!b.readEstimated), value: (b) => b.read },
  disk: { unit: 'share', approx: () => false, value: (b) => b.disk, scale: 1 },
  leaders: { unit: 'count', approx: () => false, value: (b) => b.leaders },
  // Never measured: the server deduces it from the placement (S-4), so it is always « ≈ ».
  replication: { unit: 'bytes_per_s', approx: () => true, value: (b) => b.replicated },
  requests: { unit: 'requests_per_s', approx: () => false, value: (b) => b.requests, off: (ctx) => (ctx.agents ? undefined : 'agents') },
};

/** The layer `id` over these brokers. A layer that cannot be drawn says why (`off`) and has no value, so the page can grey it with its reason. */
export function layerOf(id: LayerId, brokers: LayerBroker[], ctx: LayerContext): Layer {
  const s = SPECS[id];
  const base = { id, label: `phys.layer.${id}`, unit: s.unit, approx: s.approx(brokers) };
  const none = (off: LayerOff): Layer => ({ ...base, values: new Map(brokers.map((b) => [b.id, null])), scale: 1, top: null, off, offReason: `phys.layer.off.${off}` });
  const cause = s.off?.(ctx);
  if (cause) return none(cause);
  const values = new Map<number, number | null>();
  for (const b of brokers) {
    const v = b.online ? s.value(b) : null;
    values.set(b.id, v === undefined || v === null || !Number.isFinite(v) ? null : v);
  }
  const known = [...values.values()].filter((v): v is number => v !== null);
  // A layer nobody has a figure for is not drawn: the page says why instead of showing empty marks.
  if (!known.length) return none('no_data');
  const max = Math.max(...known);
  let top: number | null = null;
  if (max > 0) for (const [bid, v] of values) if (v === max && top === null) top = bid;
  return { ...base, values, scale: s.scale ?? (max > 0 ? max : 1), top };
}

/** The share of a mark that a value fills, 0 to 1; 0 for a broker without a value. */
export const fill = (l: Layer, id: number): number => {
  const v = l.values.get(id);
  return v === null || v === undefined ? 0 : Math.min(1, Math.max(0, v / l.scale));
};

/** Every layer, in the order of the blocks of the bar. */
export const layersOf = (brokers: LayerBroker[], ctx: LayerContext): Layer[] => LAYER_IDS.map((id) => layerOf(id, brokers, ctx));
