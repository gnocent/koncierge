// The image of a curve, as SVG and as PNG, to be put in a document.
//
// The drawing of the curve is the live <svg> of the screen: it is copied, and the style of each of its
// elements is written on it as the browser computes it, because the CSS variables of the page do not
// exist outside it. What the screen writes in HTML around the drawing (title, scale, dates, thresholds)
// is drawn again as text here, from the model Curve.svelte gives. The image is always on a light
// ground: the styles are read with the light theme forced (for the length of one synchronous read,
// nothing is painted), so that a curve taken in the dark theme is as legible on a white page.
//
// The PNG is that SVG drawn in a canvas at twice its size. No dependency.

export interface ImageModel {
  title: string;
  /** The span and the date of the view, under the title. */
  when: string;
  /** The top of the scale, written in the corner. */
  max: string;
  /** Marks on the scale (a ratio's middle and foot), `at` being the fraction of the height from the top. */
  ticks: { label: string; at: number }[];
  /** The thresholds the server draws, dashed, written in the gutter at the right of the drawing. */
  limits: { tone: 'warn' | 'bad'; label: string; at: number }[];
  /** The first and last dates of the drawing. */
  ends: [string, string];
  /** The thresholds of the operators, written under the drawing as on the screen. */
  rules: { text: string; severity: 'info' | 'warn' | 'severe' }[];
}

const WIDTH = 900;
const MARGIN = 14;
const PLOT_TOP = 56;
const PLOT_HEIGHT = 260;
const GUTTER = 64;
const RULE_STEP = 16;
const SCALE = 2;

/** The size of the SVG, and of the PNG (twice as much), for a model: the rules written under the drawing make it taller. */
export function imageSize(rules: number): { width: number; height: number } {
  return { width: WIDTH, height: PLOT_TOP + PLOT_HEIGHT + 26 + (rules ? 6 + rules * RULE_STEP : 0) + 8 };
}

const STYLE = ['fill', 'fill-opacity', 'stroke', 'stroke-width', 'stroke-opacity', 'stroke-dasharray', 'stroke-linecap', 'stroke-linejoin', 'opacity', 'stop-color', 'stop-opacity', 'vector-effect'];

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
// A computed `url(...)` is absolute: inside the image it is a reference to the gradient of the same document.
const local = (v: string) => v.replace(/url\(\s*["']?[^"')]*#([^"')]+)["']?\s*\)/g, 'url(#$1)');

/** What `fn` reads of the page with the light theme on, the theme put back before anything is painted. */
function inLight<T>(fn: (colour: (name: string) => string) => T): T {
  const root = document.documentElement;
  const was = root.getAttribute('data-theme');
  root.setAttribute('data-theme', 'light');
  try {
    return fn((name) => getComputedStyle(root).getPropertyValue(name).trim());
  } finally {
    if (was === null) root.removeAttribute('data-theme');
    else root.setAttribute('data-theme', was);
  }
}

/** A copy of the drawing whose elements carry their computed style, and nothing else that depends on the page. */
function frozen(plot: SVGSVGElement): SVGSVGElement {
  const copy = plot.cloneNode(true) as SVGSVGElement;
  const from = [plot, ...plot.querySelectorAll('*')];
  const to = [copy, ...copy.querySelectorAll('*')];
  from.forEach((el, i) => {
    const out = to[i];
    // The line of the pointer is not part of the curve.
    if (el.classList.contains('at')) return out.remove();
    for (const a of [...out.attributes]) if (a.name === 'class' || a.name === 'style' || a.name.startsWith('data-') || a.name.startsWith('aria-') || a.name === 'role') out.removeAttribute(a.name);
    if (el.tagName === 'title') return;
    const css = getComputedStyle(el);
    out.setAttribute('style', STYLE.map((p) => `${p}:${local(css.getPropertyValue(p))}`).join(';'));
  });
  return copy;
}

/** The standalone SVG of a curve, with its size. */
export function curveSVG(plot: SVGSVGElement, m: ImageModel): { svg: string; width: number; height: number } {
  const { width, height } = imageSize(m.rules.length);
  const left = MARGIN;
  const right = WIDTH - (m.limits.length ? GUTTER : MARGIN);
  const [top, plotHeight] = [PLOT_TOP, PLOT_HEIGHT];

  return inLight((colour) => {
    const [text, muted, border, surface] = [colour('--text'), colour('--muted'), colour('--border'), colour('--surface')];
    const ink = { warn: colour('--warn-ink'), bad: colour('--bad-ink'), info: muted, severe: colour('--bad-ink') };
    const line = { warn: colour('--warn'), bad: colour('--bad'), info: muted, severe: colour('--bad') };
    const drawing = frozen(plot);
    const label = (x: number, y: number, s: string, fill: string, size = 11, anchor: 'start' | 'end' = 'start', weight = 400) =>
      `<text x="${x}" y="${y.toFixed(1)}" font-size="${size}" font-weight="${weight}" text-anchor="${anchor}" fill="${fill}">${esc(s)}</text>`;
    const parts: string[] = [
      `<rect width="${width}" height="${height}" fill="#ffffff"/>`,
      label(left, 24, m.title, text, 15, 'start', 600),
      label(left, 43, m.when, muted, 11),
      `<rect x="${left}" y="${top}" width="${right - left}" height="${plotHeight}" rx="6" fill="${surface}" stroke="${border}"/>`,
      // The drawing is stretched over the plot as on the screen (preserveAspectRatio="none").
      new XMLSerializer().serializeToString(drawing).replace('<svg', `<svg x="${left}" y="${top}" width="${right - left}" height="${plotHeight}" overflow="hidden"`),
      label(left + 7, top + 14, m.max, muted, 11),
      ...m.ticks.map((k) => label(left + 7, top + plotHeight * k.at - (k.at >= 1 ? 6 : 3), k.label, muted, 11)),
      ...m.limits.map((l) => label(right + 6, top + plotHeight * l.at + 4, l.label, ink[l.tone], 10)),
      label(left, top + plotHeight + 16, m.ends[0], muted, 10.5),
      label(right, top + plotHeight + 16, m.ends[1], muted, 10.5, 'end'),
    ];
    m.rules.forEach((r, i) => {
      const y = top + plotHeight + 26 + 6 + i * RULE_STEP;
      parts.push(`<line x1="${left}" x2="${left + 16}" y1="${y - 4}" y2="${y - 4}" stroke="${line[r.severity]}" stroke-width="2"/>`, label(left + 22, y, r.text, ink[r.severity], 10.5));
    });
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" font-family="system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif">${parts.join('')}</svg>`;
    return { svg, width, height };
  });
}

/** The SVG drawn in a canvas at twice its size, then saved as PNG. */
export async function curvePNG(svg: string, width: number, height: number): Promise<Blob> {
  const img = new Image();
  img.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
  await img.decode();
  const canvas = document.createElement('canvas');
  canvas.width = width * SCALE;
  canvas.height = height * SCALE;
  const ctx = canvas.getContext('2d');
  if (!ctx) throw new Error('canvas unavailable');
  ctx.scale(SCALE, SCALE);
  ctx.drawImage(img, 0, 0, width, height);
  return new Promise((resolve, reject) => canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('PNG not made'))), 'image/png'));
}
