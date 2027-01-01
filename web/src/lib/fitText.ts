import { middle } from './moves';

let ctx: CanvasRenderingContext2D | null | undefined;

/** The drawings ask « 13px sans-serif » for the text of the page: it is written with the family of the page, which is wider. */
let family = '';
/** Read at each measure: what is drawn from one is drawn again once the fonts of the page have come (`fonts.svelte.ts`). */
let fonts: () => unknown = () => undefined;
export function measuredWith(read: () => unknown) {
  fonts = read;
}
function own(font: string): string {
  fonts();
  if (!font.endsWith('px sans-serif')) return font;
  family ||= getComputedStyle(document.documentElement).getPropertyValue('--font').trim();
  return family ? font.replace(/sans-serif$/, family) : font;
}

/** A title cut in the middle to the width it really has (measured with its own font), both ends kept; whole when it fits. */
export function fitMiddle(text: string, avail: number, font: string): string {
  if (!text || avail <= 0) return text;
  ctx ??= typeof document === 'undefined' ? null : (document.createElement('canvas').getContext('2d') ?? null);
  if (!ctx) return text;
  ctx.font = own(font);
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
  ctx.font = own(font);
  const wide = (s: string) => ctx!.measureText(s).width;
  const room = avail - 1;
  const words = text.split(/[ \t\n]+/);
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
  ctx.font = own(font);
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
  ctx.font = own(font);
  return ctx.measureText(text).width;
}

/** The least width in which a text holds on two lines, cut at one of its spaces (its width when it has none). */
export function twoLines(text: string, font: string): number {
  let least = textWidth(text, font);
  for (let i = text.indexOf(' '); i > 0; i = text.indexOf(' ', i + 1)) {
    least = Math.min(least, Math.max(textWidth(text.slice(0, i), font), textWidth(text.slice(i + 1), font)));
  }
  return least;
}
