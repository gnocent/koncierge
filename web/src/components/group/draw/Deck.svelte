<script lang="ts">
  // The last days of a disk in a small pile, its two thresholds, and the dates it will be full, dotted from its last reading. `cells`: shares
  // of 1 from `from` to `end`, hatched where not read; instants in milliseconds; the dates are written by the caller.
  import type { Cells } from '../../../lib/fil';
  import { pct, shortDate } from '../../../lib/format';
  import { holeSpans, spreadLabels } from '../../../lib/frieze';
  import { area } from '../../../lib/groupDraw';
  import { t } from '../../../lib/i18n';
  import { reading, span } from '../../../lib/readout';

  let {
    x = 0,
    y = 0,
    w = 227,
    h = 116,
    cells,
    from,
    end,
    now,
    dates,
    warn,
    bad,
  }: { x?: number; y?: number; w?: number; h?: number; cells: Cells; from: number; end: number; now: number; dates: { at: number; words: string; level: 'warn' | 'bad' }[]; warn: number; bad: number } = $props();

  const DAY = 86_400_000;
  // The axis goes a little past the last date, twelve days at most.
  const last = $derived(dates.length ? Math.max(end, Math.min(Math.max(...dates.map((d) => d.at)), now + 12 * DAY) + 0.6 * DAY) : end);
  const known = $derived(cells.filter((v): v is number => v !== null));
  // The two thresholds always show.
  const low = $derived(Math.floor(Math.min(...known, warn - 0.01) * 10) / 10);
  const X = (at: number) => x + ((at - from) / (last - from || 1)) * w;
  const Y = (v: number) => y + 22 + ((1 - v) / (1 - low)) * (h - 40);
  const base = $derived(y + h - 18);
  const shapes = $derived(area(cells, { x0: X(from), x1: X(end), base, k: (h - 40) / (1 - low) }));
  // `area` counts from zero: the pile starts at `low`.
  const lift = $derived((low * (h - 40)) / (1 - low));
  const held = $derived(known.length ? known[known.length - 1] : null);
  const read = $derived(cells.reduce<number>((last, v, i) => (v === null ? last : i), -1));
  const heldAt = $derived(read === cells.length - 1 ? now : from + ((read + 1) * (end - from)) / cells.length);
  const gaps = $derived(holeSpans(cells, from, end));
  const sorted = $derived([...dates].sort((a, b) => a.at - b.at));
  const places = $derived(spreadLabels(sorted.map((d) => Math.min(x + w, X(d.at) + 16)), 46, x + 90, x + w));
  const clip = $props.id();
  const step = $derived((end - from) / (cells.length || 1));
  const read1 = (i: number) => ({ when: span(from + i * step, step), lines: [{ key: 'disk', colour: 'var(--kept)', name: t('dashboard.say.disk'), value: cells[i] === null ? null : pct(cells[i]) }] });
</script>

<line class="top" x1={x} x2={x + w} y1={Y(1)} y2={Y(1)} />
<line class="warn" x1={x} x2={x + w} y1={Y(warn)} y2={Y(warn)} />
<line class="bad" x1={x} x2={x + w} y1={Y(bad)} y2={Y(bad)} />
<clipPath id={clip}><rect {x} {y} width={w} height={base - y} /></clipPath>
<g use:reading={{ n: cells.length, x0: X(from), x1: X(end), top: Y(1), bottom: base, read: read1 }}>
<rect x={X(from)} y={Y(1)} width={Math.max(0, X(end) - X(from))} height={Math.max(0, base - Y(1))} fill="transparent" />
<g clip-path="url(#{clip})">
  <g transform="translate(0 {lift})">
    {#each shapes as s, i (i)}
      <path d={s.fill} fill="url(#gt-kept-bed)" />
      <path class="line" d={s.line} data-curve="disk" />
    {/each}
  </g>
</g>
{#each gaps as g (g.from)}<rect x={X(g.from)} y={Y(1)} width={X(g.to) - X(g.from)} height={base - Y(1)} fill="url(#gd-missing)" />{/each}
</g>
<line class="foot" x1={x} x2={x + w} y1={base} y2={base} />
{#if held !== null}
  {#each sorted as d, i (i)}
    <path class="full {d.level}" d="M{X(heldAt)} {Y(held)}L{Math.min(x + w, X(d.at))} {Y(1)}" />
  {/each}
  <circle class="dot" cx={X(heldAt)} cy={Y(held)} r="3.5" />
{/if}
{#each sorted as d, i (i)}
  <text class="b {d.level}" x={places[i]} y={y + 14} text-anchor="end">{d.words}</text>
{/each}
<text class="m" {x} y={y + 14} font-size="12">{pct(100)}</text>
<text class="m" {x} y={y + h - 3} font-size="12">{shortDate(from)}</text>
<text class="m" x={X(now)} y={y + h - 3} font-size="12" text-anchor="middle">{t('gd.now')}</text>

<style>
  .top,
  .foot {
    stroke: var(--border-strong);
  }
  .warn {
    stroke: var(--warn);
    stroke-opacity: 0.8;
  }
  .bad {
    stroke: var(--bad);
    stroke-opacity: 0.8;
  }
  text.warn,
  text.bad {
    stroke: none;
  }
  .line {
    fill: none;
    stroke: var(--kept);
    stroke-width: 1.75;
  }
  .full {
    fill: none;
    stroke-width: 1.75;
    stroke-opacity: 1;
    stroke-dasharray: 3 3;
  }
  .dot {
    fill: var(--surface);
    stroke: var(--kept);
    stroke-width: 2;
  }
</style>
