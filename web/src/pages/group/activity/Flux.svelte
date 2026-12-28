<script lang="ts">
  // The flow: what is produced above, what is read below, and between them a spindle whose thickness and colour say the age of the oldest
  // message not read. After now, the rate of the moment, and the strong rate of the group when the server gives it.
  import type { CatchHypothesis } from '../../../lib/api/groups';
  import type { Cells } from '../../../lib/fil';
  import { fitMiddle } from '../../../lib/fitText';
  import { ageStops, area, between, holes, type Shape } from '../../../lib/groupDraw';
  import { kilo } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { fewest, reading, type ReadLine } from '../../../lib/readout';
  import { sizeOf } from '../../../lib/groupModel';
  import type { DayFrame } from './frame';
  import Holes from './Holes.svelte';
  import { band, gapSaid, lagLine, said, when } from './read';
  import { DASH, per, span, within } from './say';

  /** A thin grey line on what is read: a shift earlier (dashed) or the usual of the hour. */
  export interface Ref { kind: 'cmp' | 'usual'; label: string; cells: Cells }

  let { f, hyp = null, refs = [] }: { f: DayFrame; hyp?: CatchHypothesis | null; refs?: Ref[] } = $props();

  const uid = $props.id();
  const GUTTER = 26;
  const STEPS = [1, 2, 5, 10, 20, 25, 50, 100, 200, 500, 1000, 2000, 2500, 5000, 10_000, 20_000, 50_000, 100_000, 200_000, 500_000, 1_000_000];

  const known = (l: Cells) => l.filter((v): v is number => v !== null);
  const total = $derived(f.model.total);
  const produced = $derived(total.producedCells);
  const read = $derived(total.readCells);
  // What is produced in the topics that can be read: the rest is told apart, in grey.
  const readable = $derived.by(() => {
    // The rows of a large group have no column: the total is all there is.
    if (!f.model.rows.some((r) => r.producedCells.some((v) => v !== null))) return produced;
    const rows = f.model.rows.filter((r) => !r.past && r.producedCells.some((v) => v !== null));
    return produced.map((v, i) => (v === null ? null : rows.reduce((a, r) => a + (r.producedCells[i] ?? 0), 0)));
  });
  const none = $derived(!f.model.members.length);
  const late = $derived(total.late > 0);
  const n = $derived(f.model.win.cols);

  const half = $derived((f.y.flux.h - GUTTER) / 2);
  const up = $derived(f.y.flux.y + half);
  const down = $derived(up + GUTTER);
  const mid = $derived((up + down) / 2);
  const max = $derived(Math.max(0, ...known(produced), ...known(read), ...refs.flatMap((r) => known(r.cells)), f.story.late.length ? (hyp?.read_p95 ?? 0) : 0) * 1.05 || 1);
  const k = $derived(half / max);
  const marks = $derived.by(() => {
    const step = STEPS.filter((v) => v <= max).at(-1);
    if (!step) return [];
    return max / step >= 2 ? [step, 2 * step].filter((v) => v <= max) : [step];
  });
  const plot = $derived({ x0: f.x.x0, x1: f.x.xe });
  const above = $derived({ ...plot, base: up, k });
  const below = $derived({ ...plot, base: down, k: -k });

  // The spindle, one piece per run of known ages.
  const ages = $derived(total.behindCells);
  const worst = $derived(Math.max(900, ...known(ages)));
  const thick = (v: number) => Math.min(1, v / worst) * 10;
  const lateNow = $derived(total.behind ?? 0);
  const spindle = $derived.by(() => {
    const w = (f.x.xe - f.x.x0) / (ages.length || 1);
    const at = (i: number) => f.x.x0 + (i + 0.5) * w;
    const unknown = holes(ages);
    const out: { d: string; crest: string }[] = [];
    let from = 0;
    for (const hole of [...unknown, { from: ages.length, to: ages.length }]) {
      if (hole.from > from) {
        const crest: [number, number][] = [[f.x.x0 + from * w, thick(ages[from]!)]];
        for (let i = from; i < hole.from; i++) crest.push([at(i), thick(ages[i]!)]);
        if (hole.from === ages.length) crest.push([f.x.xn, late ? thick(lateNow) : 0]);
        else crest.push([f.x.x0 + hole.from * w, thick(ages[hole.from - 1]!)]);
        const top = crest.map(([x, h]) => `${x.toFixed(1)} ${(mid - h).toFixed(1)}`);
        const low = crest.map(([x, h]) => `${x.toFixed(1)} ${(mid + h).toFixed(1)}`).reverse();
        out.push({ d: `M${top.join('L')}L${low.join('L')}Z`, crest: `M${top.join('L')}` });
      }
      from = hole.to;
    }
    return out;
  });
  const stops = $derived(ageStops(ages).map((s) => ({ at: s.at, paint: s.paint.startsWith('url') ? 'var(--muted)' : s.paint })));

  /** More than the 0,2 % under which nothing is drawn between two curves. */
  const apart = (low: number | null, high: number | null) => (low !== null && high !== null && high - low > 0.002 * Math.max(high, 1) ? high - low : null);
  // The three of the flow in one bubble, as they face each other; the grey lines compared, then what is between the curves.
  function read_(i: number) {
    const [out, taken] = [sizeOf(total, 'produced', i), sizeOf(total, 'read', i)];
    const lines: ReadLine[] = [{ key: 'made', colour: 'var(--series-1)', name: t('gactivity.line.produced'), ...said(produced[i], out) }, lagLine(ages[i], undefined, 'lag')];
    if (!none) lines.push({ key: 'read', colour: 'var(--series-2)', name: t('gactivity.line.read'), ...said(read[i], taken) });
    for (const r of refs) lines.push({ key: r.kind, colour: 'var(--muted)', name: r.label, ...said(r.cells[i], taken) });
    const unread = none ? null : apart(read[i], readable[i]);
    const missing = f.story.past.length ? apart(readable[i], produced[i]) : null;
    if (unread !== null) lines.push({ colour: 'var(--bad)', name: t('gactivity.line.unread'), ...gapSaid(unread, total, i) });
    if (missing !== null) lines.push({ colour: 'var(--muted)', name: t('gactivity.line.missing'), ...gapSaid(missing, total, i, true) });
    const kept = fewest(lines);
    return { when: when(f.model.win, i), lines: kept.lines, more: missing === null ? kept.more : t('gactivity.tip.missing') };
  }

  const before = $derived.by(() => {
    const most = f.story.spell?.peak ?? null;
    return late && most !== null && most > 1.2 * lateNow ? most : null;
  });
  const sides = $derived(
    [
      { l: produced, y: mid - 40, name: 'gactivity.produced' as const },
      { l: read, y: mid + 32, name: 'gactivity.read' as const },
    ].map((s) => {
      const v = known(s.l);
      const lo = Math.min(...v);
      const hi = Math.max(...v);
      return { ...s, measured: v.length > 0, lo, hi };
    }),
  );

  // Too wide for the column, the two ends are rounded to the thousand rather than cut in their middle, which would read as another figure.
  function rangeSaid(lo: number, hi: number, avail: number): string {
    const fit = (a: string, b: string) => fitMiddle(t('gactivity.range', { lo: a, hi: b }), avail, '600 13px sans-serif');
    const whole = t('gactivity.range', { lo: per(lo, hi), hi: per(hi) });
    return fit(per(lo, hi), per(hi)) === whole ? whole : fit(kilo(lo), kilo(hi));
  }
</script>

{#snippet shapes(list: Shape[], fill: string, stroke: string, width = 1.5, curve?: string)}
  {#each list as s (s.line)}
    <path d={s.fill} fill={`url(#${fill})`} />
    <path data-curve={curve} d={s.line} fill="none" stroke={stroke} stroke-width={width} stroke-linejoin="round" />
  {/each}
{/snippet}

<g data-testid="activity-flux" data-anchor="debit" use:reading={band(f, n, read_)}>
  <rect class="hit" x={f.x.x0} y={f.y.flux.y} width={Math.max(0, f.x.xe - f.x.x0)} height={f.y.flux.h} />
  {#each marks as v (v)}
    {#each [up - v * k, down + v * k] as at (at)}
      <line class="grid" x1={f.x.x0} x2={f.x.x1} y1={at} y2={at} />
      <text class="m" x={f.x.l - 8} y={at + 4} font-size="12" text-anchor="end">{per(v)}</text>
    {/each}
  {/each}

  <g data-testid="activity-produced">
    {@render shapes(area(produced, above), 'gd-produced', 'var(--series-1)', 1.5, 'made')}
    <Holes cells={produced} x0={f.x.x0} x1={f.x.xe} y={f.y.flux.y} h={half} />
  </g>
  {@render shapes(between(read, readable, below), 'gd-unread-down', 'var(--bad)')}
  {#if f.story.past.length}
    {@render shapes(between(readable, produced, below), 'gd-missing', 'var(--muted)')}
  {/if}
  {#if !none || refs.length}
    <g data-testid="activity-read">
      {#if !none}
        {@render shapes(area(read, below), 'gd-read', 'var(--series-2)', 1.5, 'read')}
        <Holes cells={read} x0={f.x.x0} x1={f.x.xe} y={down} h={half} />
      {/if}
      {#each refs as r (r.kind)}
        {#each area(r.cells, below) as s (s.line)}
          <path class="ref" class:cmp={r.kind === 'cmp'} data-curve={r.kind} data-testid={`activity-${r.kind}`} d={s.line} />
        {/each}
      {/each}
    </g>
  {/if}

  <linearGradient id={`ga-age-${uid}`} gradientUnits="userSpaceOnUse" x1={f.x.x0} x2={f.x.xe} y1="0" y2="0">
    {#each stops as s (s.at)}
      <stop offset={s.at} style={`stop-color: ${s.paint}`} />
    {/each}
  </linearGradient>
  <linearGradient id={`ga-veil-${uid}`} x1="0" x2="0" y1="0" y2="1">
    <stop offset="0" class="paper" stop-opacity="0.6" /><stop offset="0.5" class="paper" stop-opacity="0" /><stop offset="1" class="paper" stop-opacity="0.6" />
  </linearGradient>
  <g>
    <!-- The band takes the pointer even where the spindle is a hair. -->
    <rect class="hit" x={f.x.x0} y={up + 2} width={Math.max(0, f.x.xe - f.x.x0)} height={GUTTER - 4} />
    {#each spindle as s (s.d)}
      <path d={s.d} fill={`url(#ga-age-${uid})`} opacity="0.92" />
      <path d={s.d} fill={`url(#ga-veil-${uid})`} stroke={`url(#ga-age-${uid})`} stroke-width="1.8" stroke-linejoin="round" />
      <!-- The upper edge alone, for the ring of the column read. -->
      <path d={s.crest} data-curve="lag" fill="none" />
    {/each}
    <Holes cells={ages} x0={f.x.x0} x1={f.x.xe} y={mid - 3} h={6} />
  </g>

  {#if f.ahead}
    {#if total.produced !== null}
      <line class="ahead produced" x1={f.x.xn} x2={f.x.x1} y1={up - total.produced * k} y2={up - total.produced * k} />
    {/if}
    {#if !none && total.read !== null}
      <line class="ahead read" x1={f.x.xn} x2={f.x.x1} y1={down + total.read * k} y2={down + total.read * k} />
    {/if}
    {#if late && hyp}
      <g use:tip={tn('gactivity.pace.tip', hyp.days ?? 7)}>
        <line class="ahead strong" x1={f.x.xn} x2={f.x.x1} y1={down + hyp.read_p95 * k} y2={down + hyp.read_p95 * k} />
        <text x={f.x.xn + 10} y={down + hyp.read_p95 * k + 15} font-size="12">{t('gactivity.pace', { v: per(hyp.read_p95) })}</text>
      </g>
    {/if}
  {/if}

  <text class="b" x="14" y={f.y.flux.y + 12}>{t('gactivity.flux')}</text>
  <text class="m" x="14" y={f.y.flux.y + 29}>msg/s</text>
  {#each sides as s (s.name)}
    <text x={f.x.v0} y={s.y}>
      {#if !s.measured}
        {DASH}
      {:else if s.hi}
        <tspan class="said">{rangeSaid(s.lo, s.hi, f.x.v1 - f.x.v0 - 44)}</tspan> msg/s
      {:else}
        <tspan class="b" class:bad={(total.produced ?? 0) > 0}>{t('gactivity.nothing')}</tspan>
      {/if}
    </text>
    <text class="m" x={f.x.v0} y={s.y + 17}>{t(s.name === 'gactivity.read' && !s.hi ? 'gactivity.readNone' : s.name, { within: within(f) })}</text>
  {/each}
  <text class="m" x={f.x.v0} y={mid + 4.5}>{before === null ? t('gactivity.lag.time') : t('gactivity.lag.most', { d: span(before) })}</text>
</g>

<style>
  .grid {
    stroke: var(--border);
  }
  .ref {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.3;
    stroke-linejoin: round;
  }
  .ref.cmp {
    stroke-dasharray: 5 3;
  }
  .ahead {
    stroke-width: 1.8;
    stroke-dasharray: 4 4;
  }
  .ahead.produced {
    stroke: var(--series-1);
  }
  .ahead.read {
    stroke: var(--series-2);
  }
  .ahead.strong {
    stroke: var(--ok);
  }
  .paper {
    stop-color: var(--surface);
  }
  .hit {
    fill: transparent;
  }
  /* Bold over « msg/s », which is not. */
  .said {
    font-weight: 600;
  }
  tspan.bad {
    fill: var(--bad-ink);
  }
</style>
