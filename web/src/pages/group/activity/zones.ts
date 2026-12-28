// One transparent zone over many lines: the line under the pointer says the column it is on, and is chosen by a click.
import { column, edge, hideReading, showReading, type Reading } from '../../../lib/readout';
import { TOP } from '../../../lib/groupDay';
import { hit } from './crowd';
import type { DayFrame } from './frame';

export interface Zone { y0: number; y1: number; read: (col: number) => Reading; pick?: () => void }
export interface Zones { f: DayFrame; n: number; list: Zone[] }

export function zones(node: SVGElement, zones: Zones) {
  let now = zones;
  const box = () => node.ownerSVGElement!.getBoundingClientRect();
  const under = (e: MouseEvent) => hit(now.list, e.clientY - box().top);
  const move = (e: PointerEvent) => {
    const { f, n } = now;
    const { left, top } = box();
    const z = under(e);
    const i = column(e.clientX - left, f.x.x0, f.x.xe, n);
    if (!z || i === null) return hideReading(node);
    const w = f.x.xe - f.x.x0;
    showReading(node, { x: left + f.x.x0 + ((i + 0.5) / n) * w, y: e.clientY, right: edge(left + f.x.xe, w), rule: [top + TOP, top + f.h - 28] }, z.read(i));
  };
  const out = (e: PointerEvent) => e.pointerType === 'mouse' && hideReading(node);
  // A line taken is not a click in the empty of the drawing.
  const click = (e: MouseEvent) => {
    const pick = under(e)?.pick;
    if (!pick) return;
    e.stopPropagation();
    pick();
  };
  node.addEventListener('pointermove', move);
  node.addEventListener('pointerdown', move);
  node.addEventListener('pointerleave', out);
  node.addEventListener('click', click);
  return {
    update: (next: Zones) => (now = next),
    destroy: () => {
      hideReading(node);
      node.removeEventListener('pointermove', move);
      node.removeEventListener('pointerdown', move);
      node.removeEventListener('pointerleave', out);
      node.removeEventListener('click', click);
    },
  };
}
