import type { MovePair } from '../api/actions';

// v34 P4b u5: "D'où vers où" (S-5) of a job, as pure data. The sources (where each replica leaves) on the left, the targets (where it arrives) on the right,
// both by broker id; one ribbon per pair, as thick as what is left to copy (with a floor, so that a pair nearly done stays drawn) and filled as far as
// what is copied. No date, no request, no rune: the spec plays it outside the browser.

/** The source of a replica that comes from no broker (the factor was raised): the answer of the server says -1. */
export const NEW_COPY = -1;

export interface MoveFlowNode {
  /** The broker id; NEW_COPY for « new copy » (a source only: it is no broker). */
  id: number;
  /** Bytes still to send (a source) or to receive (a target). */
  left: number;
  bytes: number;
  partitions: number;
}

export interface MoveFlowRibbon {
  from: number;
  to: number;
  partitions: number;
  bytes: number;
  copied: number;
  left: number;
  /** Thickness, from MIN_WIDTH to 1: the widest ribbon is 1, on one scale. */
  width: number;
  /** Share copied, 0 to 1 (1 when there was nothing to copy). */
  part: number;
  done: boolean;
}

export interface MoveFlowModel {
  sources: MoveFlowNode[];
  targets: MoveFlowNode[];
  ribbons: MoveFlowRibbon[];
}

/** The thinnest a ribbon is drawn, as a share of the widest. */
export const MIN_WIDTH = 0.12;

const byId = (a: MoveFlowNode, b: MoveFlowNode) => a.id - b.id;

/** The columns and ribbons of a job from its pairs. A pair without partition is ignored. */
export function moveFlow(pairs: MovePair[]): MoveFlowModel {
  const src = new Map<number, MoveFlowNode>();
  const dst = new Map<number, MoveFlowNode>();
  const add = (m: Map<number, MoveFlowNode>, id: number, p: MovePair) => {
    const n = m.get(id) ?? { id, left: 0, bytes: 0, partitions: 0 };
    n.left += p.left;
    n.bytes += p.bytes;
    n.partitions += p.partitions;
    m.set(id, n);
  };
  const kept = pairs.filter((p) => p.partitions > 0);
  for (const p of kept) {
    add(src, p.from, p);
    add(dst, p.to, p);
  }
  const widest = Math.max(0, ...kept.map((p) => p.left));
  const ribbons = kept
    .map((p) => ({
      from: p.from,
      to: p.to,
      partitions: p.partitions,
      bytes: p.bytes,
      copied: p.copied,
      left: p.left,
      width: widest > 0 ? Math.max(MIN_WIDTH, p.left / widest) : MIN_WIDTH,
      part: p.bytes > 0 ? Math.min(1, Math.max(0, p.copied / p.bytes)) : 1,
      done: p.done,
    }))
    .sort((a, b) => a.from - b.from || a.to - b.to);
  return { sources: [...src.values()].sort(byId), targets: [...dst.values()].sort(byId), ribbons };
}
