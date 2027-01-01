// What a curve says under the pointer: one white bubble and one layer of marks (a rule, a ring per curve) for the whole application, like
// `tip.ts`. The bubble says the date and the hour, then a line per curve. `use:reading` does it all for a drawing; a drawing that follows
// its own pointer (the frieze) calls `dotsAt` and `showReading`. Coordinates given to `showReading` are those of the window.

import { BUBBLE, onEscape } from './keys';
import { shortDate, shortTime } from './format';
import { t, tn } from './i18n';

/** `value`: null when not measured. `also`: the same measure in its other unit, in a column of its own (the bytes beside the messages).
 *  `rank`: the number it is ordered by when there are too many lines. */
export interface ReadLine { key?: string; colour: string; name: string; value: string | null; also?: string; on?: boolean; rank?: number; /** The bytes that `also` says, unless they are a floor. */ bytes?: number }
export interface Reading { when: string; lines: ReadLine[]; more?: string }
export interface Dot { x: number; y: number; colour: string; key?: string }
export interface Spot { x: number; y: number; /** The bubble goes to the left when it would pass this. */ right: number; rule?: [number, number]; dots?: Dot[] }
export interface Options {
  /** Columns of the drawing, between `x0` and `x1` in its own units (its whole width by default). */
  n: number;
  x0?: number;
  x1?: number;
  /** A rule drawn between these two, in the units of the drawing; none when the drawing has its own. */
  top?: number;
  bottom?: number;
  read: (col: number, aimed?: string) => Reading | null;
  /** ← and → and Escape, for a drawing that already takes the focus. */
  keys?: boolean;
}

// ── the pure part

/** What a point covers, from `from` for `step`, ms: « 24/12, 14:30 à 14:45 », the hour alone under two minutes, the second date when the
 *  step passes an hour and changes day. */
export function span(from: number, step: number): string {
  const start = `${shortDate(from)}, ${shortTime(from)}`;
  if (step < 120_000) return start;
  const to = from + step;
  const day = step > 3_600_000 && shortDate(to) !== shortDate(from) ? `${shortDate(to)}, ` : '';
  return `${start} ${t('readout.to')} ${day}${shortTime(to)}`;
}

/** The figure and its unit, apart, so that the figures line up; a duration and words stay whole. */
export function unit(value: string): [figure: string, unit: string] {
  const m = /^((?:[≈<>≥]\s?)?[−+-]?\d(?:[\d.,]|\s(?=\d))*(?:\s(?:k|M|Md|bn)(?![\w/]))?)\s+([^\d]+)$/.exec(value);
  return m && !/^(s|min|h|j|d|k|M|Md|bn)$/.test(m[2]) ? [m[1], m[2]] : [value, ''];
}

/** `most` lines at the most, the one aimed at always among them, the greatest `rank` first; the others are counted. */
export function fewest(lines: ReadLine[], most = 6): { lines: ReadLine[]; more?: string } {
  if (lines.length <= most) return { lines };
  const ranked = [...lines].sort((a, b) => (b.rank ?? -Infinity) - (a.rank ?? -Infinity) || 0);
  const aimed = ranked.find((l) => l.on);
  const kept = new Set(aimed ? [...ranked.filter((l) => l !== aimed).slice(0, most - 1), aimed] : ranked.slice(0, most));
  const rest = ranked.filter((l) => !kept.has(l));
  const known = rest.filter((l) => l.rank !== undefined && l.value !== null);
  let more = tn('readout.others', rest.length);
  if (known.length) {
    const [hi, lo] = [known[0].value!, known[known.length - 1].value!];
    const range = (lo: string, hi: string) => t('readout.range', { lo: unit(lo)[1] === unit(hi)[1] ? unit(lo)[0] : lo, hi });
    more += range(lo, hi);
    // The most messages are not always the most bytes: this range has its own ends, and is not said when a line has none.
    const heavy = known.filter((l) => l.bytes === 0 || (l.also && l.bytes !== undefined)).sort((a, b) => b.bytes! - a.bytes!);
    const much = heavy.length === known.length ? heavy[0].also : undefined;
    // No message has no bytes to say beside it: it is 0 in a range.
    const few = much && (heavy[heavy.length - 1].also ?? `0 ${unit(much)[1]}`);
    // Under the lines, where the room is short: the second range is not cut before its unit.
    if (much && few) more += range(few, much).replace(/(?<=\d|≈|≥) /g, '\u00a0');
  }
  return { lines: ranked.filter((l) => kept.has(l)), more };
}

/** The column under `x`, or null outside the plot. */
export const column = (x: number, x0: number, x1: number, n: number): number | null =>
  x < x0 || x > x1 || !(x1 > x0) || n < 1 ? null : Math.min(n - 1, Math.floor(((x - x0) / (x1 - x0)) * n));

/** Where a path whose abscissa only grows crosses `x`; null when it has nothing within `tolerance` of it (a hole). */
export function pointAtX(path: { getTotalLength: () => number; getPointAtLength: (l: number) => { x: number; y: number } }, x: number, tolerance: number): { x: number; y: number } | null {
  let lo = 0, hi = path.getTotalLength();
  for (let i = 0; i < 24 && hi - lo > 0.25; i++) {
    const mid = (lo + hi) / 2;
    if (path.getPointAtLength(mid).x < x) lo = mid;
    else hi = mid;
  }
  // The two ends of what is left: on a jump over a hole they stand far apart.
  const [a, b] = [path.getPointAtLength(lo), path.getPointAtLength(hi)];
  const p = Math.abs(a.x - x) <= Math.abs(b.x - x) ? a : b;
  return Math.abs(p.x - x) <= tolerance ? p : null;
}

/** Beside the pointer and centred on it, at the left when it would pass `at.right`; above the finger, or when neither side holds it. */
export function place(at: Spot, w: number, h: number, view: { w: number; h: number }, finger: boolean): { left: number; top: number } {
  const within = (v: number, most: number) => Math.max(8, Math.min(v, most - 8));
  if (!finger) {
    const left = at.x + 14 + w <= at.right ? at.x + 14 : at.x - 14 - w;
    if (left >= 8 && left + w <= view.w - 8) return { left, top: within(at.y - h / 2, view.h - h) };
  }
  const ys = [at.y, ...(at.dots ?? []).map((d) => d.y)];
  const over = Math.min(...ys) - 34 - h;
  return { left: within(at.x - w / 2, view.w - w), top: over >= 8 ? over : within(Math.max(...ys) + 34, view.h - h) };
}

/** The curve aimed at: the one whose point is the nearest to the pointer. */
export const nearest = (dots: Dot[], y: number): string | undefined => [...dots].sort((a, b) => Math.abs(a.y - y) - Math.abs(b.y - y))[0]?.key;

/** The lines with the one aimed at in bold, unless the drawing says which. */
export const aim = (lines: ReadLine[], aimed: string | undefined): ReadLine[] =>
  lines.some((l) => l.on !== undefined) ? lines : lines.map((l) => ({ ...l, on: aimed !== undefined && l.key === aimed }));

// ── the page

/** The rings of the paths marked `data-curve` inside `root`, where they cross the abscissa `x`; `step`: the width of a column. */
export function dotsAt(root: Element, x: number, step: number): Dot[] {
  const found = new Map<string, Dot & { off: number }>();
  for (const path of root.querySelectorAll<SVGPathElement>('path[data-curve]')) {
    const m = path.getScreenCTM();
    if (!m?.a) continue;
    const p = pointAtX(path, (x - m.e) / m.a, step / Math.abs(m.a));
    if (!p) continue;
    const key = path.dataset.curve!;
    const dot = { x: m.a * p.x + m.e, y: m.d * p.y + m.f, key, colour: getComputedStyle(path).stroke, off: Math.abs(m.a * p.x + m.e - x) };
    if (!found.has(key) || found.get(key)!.off > dot.off) found.set(key, dot);
  }
  return [...found.values()];
}

/** The rings to draw: those of the lines that have a value, a hole has none. */
export const rings = (dots: Dot[], lines: ReadLine[]): Dot[] =>
  dots.flatMap((d) => lines.filter((l) => l.key === d.key && l.value !== null).map((l) => ({ ...d, colour: l.colour })));

/** The right edge of a curve for the bubble: its own when it is wide, else that of the content beside the column of the right. */
export const edge = (right: number, width: number): number =>
  width > 400 ? right : (document.querySelector('[data-testid="side-panel"]')?.getBoundingClientRect().left ?? innerWidth) - 12;

let bubble: HTMLDivElement | null = null;
let marks: HTMLDivElement | null = null;
let owner: Element | null = null;
// Where the owner stood when the bubble was laid: a scroll that does not move it hides nothing.
let stood = { left: 0, top: 0 };
let finger = false;

if (typeof window !== 'undefined') {
  const pointer = (e: PointerEvent) => (finger = e.pointerType === 'touch');
  addEventListener('pointermove', pointer, true);
  addEventListener('pointerdown', (e) => {
    pointer(e);
    if (owner && !owner.contains(e.target as Node)) drop();
  }, true);
  addEventListener('scroll', () => {
    if (!owner) return;
    const r = owner.getBoundingClientRect();
    if (Math.abs(r.left - stood.left) > 1 || Math.abs(r.top - stood.top) > 1) drop();
  }, true);
  onEscape(BUBBLE, () => {
    if (!owner) return false;
    drop(true);
    return true;
  });
}

function element(tag: string, cls: string, text = ''): HTMLElement {
  const e = document.createElement(tag);
  e.className = cls;
  if (text) e.textContent = text;
  return e;
}

/** Hides the bubble and tells its owner, which may show something else in its place; `detail`: it was closed by Escape. */
function drop(escaped = false) {
  const was = owner;
  if (!was) return;
  owner = null;
  bubble!.style.display = 'none';
  marks!.replaceChildren();
  was.dispatchEvent(new CustomEvent('readouthide', { detail: escaped }));
}

export function showReading(node: Element, at: Spot, r: Reading): void {
  if (!bubble || !marks) {
    bubble = element('div', 'readout') as HTMLDivElement;
    bubble.dataset.testid = 'readout';
    marks = element('div', 'readout-marks') as HTMLDivElement;
  }
  if (owner !== node) drop();
  owner = node;
  stood = node.getBoundingClientRect();
  // A panel open in the top layer would cover what is left in the body.
  const host = node.closest(':popover-open') ?? document.body;
  if (bubble.parentElement !== host) host.append(marks, bubble);

  const two = r.lines.some((l) => l.also);
  const list = element('div', two ? 'readout-lines two' : 'readout-lines');
  for (const l of r.lines) {
    const row = element('div', l.on ? 'readout-line on' : 'readout-line');
    const ring = element('i', l.value === null ? 'none' : '');
    ring.style.borderColor = l.colour;
    row.append(ring, element('span', 'n', l.name));
    const [figure, said] = l.value === null ? [t('readout.unmeasured'), ''] : unit(l.value);
    row.append(element('span', l.value === null ? 'v none' : said ? 'v' : 'v whole', figure));
    if (said) row.append(element('span', 'u', said));
    if (two) {
      const [other, its] = unit(l.also ?? '');
      row.append(element('span', 'v also', other), element('span', 'u', its));
    }
    list.append(row);
  }
  bubble.replaceChildren(element('div', 'readout-when', r.when), list, ...(r.more ? [element('div', 'readout-more', r.more)] : []));

  const drawn: HTMLElement[] = [];
  if (at.rule) {
    // The bars at the top and the bottom of the page stay over the drawing: the rule stops at their edge.
    const edgeOf = (bar: string) => document.querySelector(bar)?.getBoundingClientRect();
    const from = Math.max(at.rule[0], edgeOf('.screen > .entete')?.bottom ?? 0);
    const to = Math.min(at.rule[1], edgeOf('[data-testid="foot"]')?.top ?? innerHeight);
    const rule = element('i', 'readout-rule');
    Object.assign(rule.style, { left: `${at.x}px`, top: `${from}px`, height: `${Math.max(0, to - from)}px` });
    drawn.push(rule);
  }
  for (const d of at.dots ?? []) {
    const dot = element('i', 'readout-dot');
    Object.assign(dot.style, { left: `${d.x}px`, top: `${d.y}px`, borderColor: d.colour });
    drawn.push(dot);
  }
  marks.replaceChildren(...drawn);

  // Measured from the corner, so that no edge squeezes it.
  Object.assign(bubble.style, { display: 'block', left: '0px', top: '0px' });
  const to = place(at, bubble.offsetWidth, bubble.offsetHeight, { w: document.documentElement.clientWidth, h: innerHeight }, finger);
  bubble.style.left = `${to.left}px`;
  bubble.style.top = `${to.top}px`;
}

/** Hides the bubble when `node` holds it. */
export function hideReading(node: Element): void {
  if (owner === node) drop();
}

/** Where the pointer is in a drawing, in the units it is laid out in: the preview of a block shows it smaller than its size. */
export function pointIn(svg: SVGGraphicsElement, e: PointerEvent): { x: number; y: number } {
  const m = svg.getScreenCTM();
  return m ? { x: (e.clientX - m.e) / m.a, y: (e.clientY - m.f) / m.d } : { x: 0, y: 0 };
}

/** Svelte action: the drawing says, under the pointer or the finger, what `read` gives for the column, with a ring on each of its paths
 *  marked `data-curve="<key of a line>"`. It stops no click. */
export function reading(node: Element, options: Options) {
  let o = options;
  let col: number | null = null;
  // Of the window, from the corner of the drawing: what scrolls before the next image moves both.
  let pointer = { x: 0, y: 0 };
  let frame = 0;

  const geometry = () => {
    const m = node instanceof SVGGraphicsElement ? node.getScreenCTM() : null;
    const r = node.getBoundingClientRect();
    const [left, top, sx, sy] = m ? [m.e, m.f, m.a, m.d] : [r.left, r.top, 1, 1];
    return { left, top, sx, sy, r, x0: o.x0 ?? 0, x1: o.x1 ?? r.width / sx };
  };
  const mid = (g: ReturnType<typeof geometry>, i: number) => g.left + (g.x0 + ((i + 0.5) / o.n) * (g.x1 - g.x0)) * g.sx;

  function show() {
    if (col === null) return hideReading(node);
    const g = geometry();
    const x = mid(g, col);
    const dots = dotsAt(node, x, ((g.x1 - g.x0) / o.n) * g.sx);
    const y = g.r.top + pointer.y;
    const aimed = nearest(dots, y);
    const r = o.read(col, aimed);
    if (!r) return hideReading(node);
    showReading(node, {
      x,
      y,
      right: edge(g.left + g.x1 * g.sx, (g.x1 - g.x0) * g.sx),
      rule: o.top === undefined || o.bottom === undefined ? undefined : [g.top + o.top * g.sy, g.top + o.bottom * g.sy],
      dots: rings(dots, r.lines),
    }, { ...r, lines: aim(r.lines, aimed) });
  }
  const move = (e: Event) => {
    const p = e as PointerEvent;
    const at = node.getBoundingClientRect();
    pointer = { x: p.clientX - at.left, y: p.clientY - at.top };
    frame ||= requestAnimationFrame(() => {
      frame = 0;
      const g = geometry();
      col = column((g.r.left + pointer.x - g.left) / g.sx, g.x0, g.x1, o.n);
      show();
    });
  };
  const stop = () => {
    cancelAnimationFrame(frame);
    frame = 0;
    col = null;
    hideReading(node);
  };
  const leave = (e: Event) => (e as PointerEvent).pointerType === 'mouse' && stop();
  const key = (e: Event) => {
    const k = (e as KeyboardEvent).key;
    if (!o.keys) return;
    if (k === 'Escape') return stop();
    if (k !== 'ArrowLeft' && k !== 'ArrowRight') return;
    e.preventDefault();
    col = Math.min(o.n - 1, Math.max(0, (col ?? (k === 'ArrowLeft' ? o.n : -1)) + (k === 'ArrowLeft' ? -1 : 1)));
    const g = geometry();
    pointer = { x: mid(g, col) - g.r.left, y: g.r.height / 2 };
    show();
  };

  // A browser gives the focus to a drawing that listens to it, with a frame around: only where the keys are read.
  const heard: [string, (e: Event) => void][] = [['pointermove', move], ['pointerdown', move], ['pointerleave', leave], ...(o.keys ? ([['keydown', key], ['focusout', stop]] as [string, (e: Event) => void][]) : [])];
  for (const [name, hear] of heard) node.addEventListener(name, hear);
  return {
    update(next: Options) {
      o = next;
      if (owner === node) show();
    },
    destroy() {
      stop();
      for (const [name, hear] of heard) node.removeEventListener(name, hear);
    },
  };
}
