// Pure geometry of the "thread of the object": lanes drawn on one shared time axis. No Svelte, no api, no clock.
export type Cells = (number | null)[];
/** The shared window: `from` in Unix seconds, `step` seconds per column. */
export interface Win { from: number; step: number; cols: number }
/** An inclusive range of columns. */
export interface Span { from: number; to: number }
export interface Ribbon { segments: { from: number; to: number; d: string }[]; gaps: Span[] }

const r = (n: number) => Math.round(n * 100) / 100;
/** The x of a column (its centre) for a drawing of this width; with `edge`, its left edge. */
export const x = (win: Win, col: number, width: number, edge = false) => ((col + (edge ? 0 : 0.5)) / win.cols) * width;

/** Brings a series of any step (15 s to 1 h) onto the columns of the window: mean of the non-null source cells overlapping a column, null if none. */
export function resample(values: Cells, srcFrom: number, srcStep: number, win: Win): Cells {
  const out: Cells = [];
  for (let c = 0; c < win.cols; c++) {
    const s = win.from + c * win.step - srcFrom;
    const i0 = Math.max(0, Math.floor(s / srcStep));
    const i1 = Math.min(values.length - 1, Math.ceil((s + win.step) / srcStep) - 1);
    let sum = 0, n = 0;
    for (let i = i0; i <= i1; i++) { const v = values[i]; if (v != null) { sum += v; n++; } }
    out.push(n ? sum / n : null);
  }
  return out;
}

/** A round upper bound for a maximum and 3 to 5 graduations (multiples of the step, from the first to the bound). */
export function niceScale(max: number): { max: number; ticks: number[] } {
  const m = max > 0 && isFinite(max) ? max : 1;
  const mag = Math.pow(10, Math.floor(Math.log10(m / 5)));
  const step = [1, 2, 2.5, 5, 10].map((k) => k * mag).find((s) => Math.ceil(m / s - 1e-9) <= 5) as number;
  const n = Math.ceil(m / step - 1e-9);
  return { max: r(n * step), ticks: Array.from({ length: n }, (_, i) => r((i + 1) * step)) };
}

/** The same for bytes: the step is round in the binary unit the maximum falls in (B, KiB, MiB…), so 0.5 / 1 / 1.5 / 2 / 2.5 MiB, never 1.91 MiB. */
export function niceScaleBytes(max: number): { max: number; ticks: number[] } {
  const m = max > 0 && isFinite(max) ? max : 1;
  const unit = Math.pow(1024, Math.max(0, Math.min(5, Math.floor(Math.log(m) / Math.log(1024) + 1e-9))));
  const s = niceScale(m / unit);
  return { max: s.max * unit, ticks: s.ticks.map((t) => t * unit) };
}

/** Column and value of the maximum (the first on a tie); null for an empty or all-null series. */
export function peak(values: Cells): { col: number; value: number } | null {
  let best: { col: number; value: number } | null = null;
  values.forEach((v, col) => { if (v != null && (!best || v > best.value)) best = { col, value: v }; });
  return best;
}

/** The runs of columns where `ok(value)` holds. */
function runs(values: Cells, ok: (v: number | null) => boolean): Span[] {
  const out: Span[] = [];
  values.forEach((v, i) => {
    if (!ok(v)) return;
    const last = out[out.length - 1];
    if (last && last.to === i - 1) last.to = i; else out.push({ from: i, to: i });
  });
  return out;
}

/** A ribbon from the axis: `dir` +1 above it, -1 mirrored below it; `max` is the value that reaches `height`. Continuous runs become closed
 *  paths, runs of null become gaps to hatch as "no data". */
export function ribbon(values: Cells, dir: 1 | -1, win: Win, width: number, axisY: number, height: number, max: number): Ribbon {
  const half = width / win.cols / 2;
  const segments = runs(values, (v) => v != null).map(({ from, to }) => {
    const pts: string[] = [];
    for (let c = from; c <= to; c++) {
      const cx = x(win, c, width);
      const y = axisY - dir * Math.min((values[c] as number) / max, 1) * height;
      if (c === from) pts.push(`${r(cx - half)} ${r(y)}`);
      pts.push(`${r(cx)} ${r(y)}`);
      if (c === to) pts.push(`${r(cx + half)} ${r(y)}`);
    }
    return { from, to, d: `M${r(x(win, from, width) - half)} ${r(axisY)}L${pts.join('L')}L${r(x(win, to, width) + half)} ${r(axisY)}Z` };
  });
  return { segments, gaps: runs(values, (v) => v == null) };
}

/** A band between two ribbons of the same side of the axis (`lower` ≤ `upper`, both on the scale of `max`): the layer of a stack. One closed
 *  path per continuous run of `upper`; a null in `lower` counts as zero. */
export function band(lower: Cells, upper: Cells, dir: 1 | -1, win: Win, width: number, axisY: number, height: number, max: number): string[] {
  const half = width / win.cols / 2;
  const yAt = (v: number | null | undefined) => axisY - dir * Math.min((v ?? 0) / max, 1) * height;
  return runs(upper, (v) => v != null).map(({ from, to }) => {
    const cols = Array.from({ length: to - from + 1 }, (_, i) => from + i);
    const up = cols.map((c) => `${r(x(win, c, width))} ${r(yAt(upper[c]))}`);
    const down = [...cols].reverse().map((c) => `${r(x(win, c, width))} ${r(yAt(lower[c]))}`);
    const l = x(win, from, width) - half, h = x(win, to, width) + half;
    return `M${r(l)} ${r(yAt(lower[from]))}L${r(l)} ${r(yAt(upper[from]))}L${up.join('L')}L${r(h)} ${r(yAt(upper[to]))}L${r(h)} ${r(yAt(lower[to]))}L${down.join('L')}Z`;
  });
}

/** The lens: a shape symmetric about the axis whose thickness follows a series, at most `maxHalf` on each side. Empty string when nothing is above zero. */
export function lens(values: Cells, win: Win, width: number, axisY: number, maxHalf: number, max: number): string {
  return runs(values, (v) => v != null && v > 0).map(({ from, to }) => {
    const h = (c: number) => Math.min((values[c] as number) / max, 1) * maxHalf;
    // A lone column keeps the width of a column: a diamond from one edge to the other.
    if (from === to) {
      const w = width / win.cols / 2, cx = x(win, from, width);
      return `M${r(cx - w)} ${r(axisY)}L${r(cx)} ${r(axisY - h(from))}L${r(cx + w)} ${r(axisY)}L${r(cx)} ${r(axisY + h(from))}Z`;
    }
    const cols = Array.from({ length: to - from + 1 }, (_, i) => from + i);
    const top = cols.map((c) => `${r(x(win, c, width))} ${r(axisY - h(c))}`);
    const bottom = cols.reverse().map((c) => `${r(x(win, c, width))} ${r(axisY + h(c))}`);
    return `M${top.join('L')}L${bottom.join('L')}Z`;
  }).join('');
}

const pad = (n: number) => String(n).padStart(2, '0');
/** The graduations of the time axis for a window of 1 h to 15 days: `offsetMin` is the UTC offset in minutes (a parameter, never the machine's).
 *  Below one day the label is "HH:mm" ("DD/MM" at midnight when the window passes one day), from one day up "DD/MM"; a tick falls on a multiple of the step in local time. */
export function hourTicks(win: Win, offsetMin: number | ((t: number) => number), width: number): { col: number; x: number; label: string }[] {
  const span = win.cols * win.step;
  const off = typeof offsetMin === 'number' ? () => offsetMin * 60 : (t: number) => offsetMin(t) * 60;
  const stepMin = [15, 30, 60, 120, 360, 720, 1440, 2880].find((m) => span / (m * 60) <= 8) ?? 2880;
  const step = stepMin * 60;
  const out: { col: number; x: number; label: string }[] = [];
  // Each mark takes the offset of its own date; an hour that the clock skips has none.
  const first = off(win.from);
  for (let wall = Math.ceil((win.from + first) / step) * step; ; wall += step) {
    const t = wall - off(wall - first);
    if (t >= win.from + span) break;
    if (t < win.from || t + off(t) !== wall) continue;
    const d = new Date(wall * 1000), col = (t - win.from) / win.step;
    const dated = stepMin >= 1440 || (span > 86400 && d.getUTCHours() === 0 && d.getUTCMinutes() === 0);
    out.push({ col, x: r((col / win.cols) * width), label: !dated ? `${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}` : `${pad(d.getUTCDate())}/${pad(d.getUTCMonth() + 1)}` });
  }
  return out;
}

/** The note on the peak of the lag: the lag, the age of the oldest unread message served at that column (seconds; "—" when that column has none), the time. Without a series of ages the note says none. */
export function peakNote(label: string, behind: Cells | undefined, col: number, when: string, fmtSpan: (seconds: number) => string): string {
  const age = behind?.[col];
  return [label, !behind ? '' : age == null ? '—' : fmtSpan(age), when].filter(Boolean).join(' · ');
}
