import { middle } from './moves';

let ctx: CanvasRenderingContext2D | null | undefined;

/** A title cut in the middle to the width it really has (measured with its own font), both ends kept; whole when it fits. */
export function fitMiddle(text: string, avail: number, font: string): string {
  if (!text || avail <= 0) return text;
  ctx ??= typeof document === 'undefined' ? null : (document.createElement('canvas').getContext('2d') ?? null);
  if (!ctx) return text;
  ctx.font = font;
  const wide = (s: string) => ctx!.measureText(s).width;
  if (wide(text) <= avail) return text;
  let lo = 2;
  let hi = text.length - 1;
  let best = middle(text, lo);
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    const cut = middle(text, mid);
    if (wide(cut) <= avail) {
      best = cut;
      lo = mid + 1;
    } else hi = mid - 1;
  }
  return best;
}

/** A phrase that may take `lines` lines of `avail` px (measured with its own font): whole when it fits, otherwise cut from the end with
 * « … » so that the last line fits too. The browser wraps the result at the same spaces; a single word wider than a line is left to it. */
export function fitLines(text: string, avail: number, font: string, lines: number): string {
  if (!text || avail <= 0) return text;
  ctx ??= typeof document === 'undefined' ? null : (document.createElement('canvas').getContext('2d') ?? null);
  if (!ctx) return text;
  ctx.font = font;
  const wide = (s: string) => ctx!.measureText(s).width;
  const room = avail - 1;
  const words = text.split(/\s+/);
  const done: string[] = [];
  let line = '';
  let i = 0;
  for (; i < words.length; i++) {
    const next = line ? `${line} ${words[i]}` : words[i];
    if (wide(next) <= room) {
      line = next;
      continue;
    }
    if (done.length + 1 >= lines) break;
    done.push(line);
    line = words[i];
  }
  if (i === words.length) return text;
  let last = [line, ...words.slice(i)].filter(Boolean).join(' ');
  while (last.length > 1 && wide(`${last}…`) > room) last = last.slice(0, -1).trimEnd();
  return [...done, `${last}…`].join(' ');
}

/** A name cut at its start to the width it really has (measured with its own font), the end kept readable; whole when it fits. */
export function fitEnd(text: string, avail: number, font: string): string {
  if (!text || avail <= 0) return text;
  ctx ??= typeof document === 'undefined' ? null : (document.createElement('canvas').getContext('2d') ?? null);
  if (!ctx) return text;
  ctx.font = font;
  const wide = (s: string) => ctx!.measureText(s).width;
  if (wide(text) <= avail) return text;
  let lo = 1;
  let hi = text.length - 1;
  let best = `…${text.slice(-1)}`;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    const cut = `…${text.slice(-mid)}`;
    if (wide(cut) <= avail) {
      best = cut;
      lo = mid + 1;
    } else hi = mid - 1;
  }
  return best;
}

/** The width of a text in its own font (measured on a canvas), or an estimate of the monospaced face where none exists. */
export function textWidth(text: string, font: string): number {
  ctx ??= typeof document === 'undefined' ? null : (document.createElement('canvas').getContext('2d') ?? null);
  if (!ctx) return text.length * 7.5;
  ctx.font = font;
  return ctx.measureText(text).width;
}
