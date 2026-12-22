// The map of a group by an axis (v57): the blocks and tiles of the squarified map, before they are drawn. Pure, types only.
import type { GroupAxes, Position } from './api/groups';
import { lagShown } from './lagtime.ts';
import { groupPositions, lagTier, partitionLagSeconds, stopped, type AxisCtx } from './groupAxes.ts';

export interface MapTile {
  p: Position;
  /** The area of the tile: the rate produced, or 1 when no partition has a known one. */
  w: number;
  sec: number | null;
  tier: number | null;
  /** The time exceeds the retention of the group: the lag is told in messages. */
  beyond: boolean;
  stopped: boolean;
  trend: 'up' | 'down' | 'flat';
}

export interface MapBlock {
  key: string;
  label: string;
  /** Partitions of the block, drawn or not. */
  n: number;
  /** Share of the lag and of the load (0 to 1): read from the server when it names the value, computed here otherwise. */
  lag: number;
  load: number;
  /** Share of the reading (0 to 1), for a group read by its reading rather than its lag: the server share in mode read. */
  read: number;
  /** The value carries the excess the server found on the axis. */
  excess: boolean;
  w: number;
  tiles: MapTile[];
}

export interface MapModel {
  blocks: MapBlock[];
  /** The positions left out by the cap, the least behind. */
  dropped: number;
}

/** The excess from which a value is underlined. */
export const EXCESS_MIN = 0.15;

/** Blocks and tiles of a group's positions along an axis. Every position is kept, up to `max` (the most behind first). */
export function buildMap(positions: Position[], by: string, ctx: AxisCtx, axes: GroupAxes | null | undefined, usual: number | null | undefined, max: number, retentionMs?: number | null): MapModel {
  const axis = axes?.axes.find((a) => a.axis === by);
  const byProd = positions.some((p) => (p.produced ?? 0) > 0);
  const weight = (p: Position): number => (byProd ? Math.max(p.produced ?? 0, 0.01) : 1);
  const totLag = positions.reduce((n, p) => n + (p.lag ?? 0), 0);
  const totW = positions.reduce((n, p) => n + weight(p), 0);
  const totRead = positions.reduce((n, p) => n + (p.rate ?? 0), 0);
  const total = positions.length;
  const all = groupPositions(positions, by, ctx, axis);
  const keep = new Set([...positions].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0)).slice(0, max));
  const blocks: MapBlock[] = [];
  for (const g of all) {
    const tiles = g.positions
      .filter((p) => keep.has(p))
      .map((p): MapTile => {
        const sec = partitionLagSeconds(p.lag ?? 0, usual, total);
        return { p, w: weight(p), sec, tier: lagTier(p.lag ? sec : 0), beyond: sec !== null && !!p.lag && lagShown(p.lag, sec, retentionMs).kind === 'messages', stopped: stopped(p), trend: p.trend === 'rising' ? 'up' : p.trend === 'falling' ? 'down' : 'flat' };
      })
      .sort((a, b) => b.w - a.w);
    if (!tiles.length) continue;
    const v = axis?.values.find((x) => x.key === g.key);
    const sumW = g.positions.reduce((n, p) => n + weight(p), 0);
    blocks.push({
      key: g.key,
      label: g.label,
      n: g.positions.length,
      lag: v ? v.share : totLag ? g.positions.reduce((n, p) => n + (p.lag ?? 0), 0) / totLag : 0,
      load: v ? v.load : totW ? sumW / totW : 0,
      read: v ? v.share : totRead ? g.positions.reduce((n, p) => n + (p.rate ?? 0), 0) / totRead : 0,
      excess: !!axis && axis.top === g.key && axis.excess >= EXCESS_MIN,
      w: tiles.reduce((n, t) => n + t.w, 0),
      tiles,
    });
  }
  return { blocks, dropped: total - blocks.reduce((n, b) => n + b.tiles.length, 0) };
}
