<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `parallel`: one axis per measure from zero to its largest, one smoothed line per object. A broker takes the colour of its
  // rack; the first of two axes at least is drawn thick and named, a broker with no replica dashed. The line closest to the pointer (or
  // focused) stands out with its values; a click opens the page of its object.
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { rackPaint } from '../../lib/groupDraw';
  import { untrack } from 'svelte';
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { hitParallel, layoutParallel, parallelMode, readingParallel, type ParallelRow } from '../../lib/dashboardParallel';
  import { fitEnd, fitLines, textWidth } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import { pointIn } from '../../lib/readout';
  import { hideTip, showTip } from '../../lib/tip';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `pl${++seq}`;
  const PX = 12; // the smallest size of the charter
  const SWATCH = 14; // the dot of a rack and its gap, in the legend
  const ITEM_GAP = 8;

  let w = $state(0);
  let h = $state(0);
  let lw = $state(0);
  let box = $state<HTMLElement>();
  let family = $state('sans-serif');
  $effect(() => {
    if (box) family = getComputedStyle(box).fontFamily || family;
  });
  const font = $derived(`${PX}px ${family}`);
  const bold = $derived(`600 ${PX}px ${family}`);
  const width = $derived((s: string, strong = false) => textWidth(s, strong ? bold : font));
  // A name keeps its end, where two topics differ; a header is a phrase, it keeps its start.
  const cut = $derived((s: string, avail: number, strong = false) => (strong ? fitEnd(s, avail, bold) : fitLines(s, avail, font, 1)));

  const par = $derived(data.parallel);
  const cluster = $derived(block.clusters[0] ?? '');
  const mode = $derived(parallelMode(block.w, block.h));
  const drawn = $derived(!!par && par.axes.length > 0 && par.rows.some((r) => r.values.some((v) => v !== null)));
  const noun = (m: string) => t(`dashboard.measure.${m}` as never).replace(/\s*\(.*\)$/, '');
  const written = (r: { name: string; empty: boolean }) => `${block.object === 'broker' ? t('dashboard.parallel.broker', { id: r.name }) : objectLabel(r.name)}${r.empty ? ` ${t('dashboard.parallel.empty')}` : ''}`;
  // Two measures may differ by their unit alone: those keep it.
  const header = (m: string) => ((par?.axes ?? []).filter((a) => noun(a.measure) === noun(m)).length > 1 ? t(`dashboard.measure.${m}` as never) : noun(m));
  // The two measures of the leaders have a long title: a word when it does not fit on one line.
  const short = (m: string) => (m === 'broker_leaders' || m === 'rack_leaders' ? t('dashboard.parallel.leaders') : undefined);
  const layout = $derived(layoutParallel(par, { w, h, cols: block.w, rows: block.h }, { label: header, width, cut, name: written, short }));

  // One colour per rack, in the order of their names; the other objects have one.
  const racks = $derived(block.object === 'broker' ? [...new Set((par?.rows ?? []).map((r) => r.rack).filter(Boolean))].sort() : []);
  const colors = $derived([...racks.map((r) => rackPaint(r, racks as string[])), block.object === 'broker' ? 'var(--rack-n)' : paintOf(inkOf(par?.axes[0]?.measure ?? '')).line]);
  const tone = (rack: string) => {
    const i = racks.indexOf(rack);
    return i < 0 ? racks.length : i;
  };

  const say = (v: number, axis: number) => figure(v, chartUnit(layout.axes[axis].unit));
  const tipText = (r: ParallelRow) => {
    const head =
      block.object === 'broker'
        ? [t('dashboard.parallel.broker', { id: r.name }), r.rack, r.empty ? t('dashboard.parallel.empty') : ''].filter(Boolean).join(' · ')
        : objectLabel(r.name);
    return [block.object === 'broker' ? head.charAt(0).toUpperCase() + head.slice(1) : head, ...layout.axes.map((a, i) => t('dashboard.parallel.value', { measure: a.title, value: r.values[i] == null ? '—' : say(r.values[i]!, i) }))].join('\n');
  };

  // The object read: by name, so that a later answer keeps it.
  let read = $state<string | null>(null);
  const active = $derived(read === null ? -1 : layout.rows.findIndex((r) => r.name === read));
  const values = $derived(active < 0 ? [] : readingParallel(layout, active, w, say, (s) => width(s, true)));
  const shapes: Record<string, SVGGElement> = {};

  // The shape that holds the bubble: kept apart, for its row may be gone from a later answer.
  let tipped: Element | null = null;
  function tell(name: string | null) {
    const r = layout.rows.find((o) => o.name === name);
    if (r && shapes[r.name]) showTip((tipped = shapes[r.name]), tipText(r));
  }
  function follow(name: string | null) {
    if (name === read) return;
    if (tipped) hideTip(tipped);
    read = name;
    tell(name);
  }
  // A new answer: the bubble of the object read says its new values, or goes with the object.
  $effect(() => {
    void data;
    untrack(() => {
      if (read === null) return;
      if (drawn && layout.rows.some((o) => o.name === read)) tell(read);
      else follow(null);
    });
  });
  function move(e: PointerEvent) {
    const at = pointIn(e.currentTarget as SVGSVGElement, e);
    const i = hitParallel(layout, at.x, at.y);
    follow(i === null ? null : layout.rows[i].name);
  }

  // A figure at the head of an axis, kept inside the block: it is never cut.
  const centred = (text: string, x: number) => {
    const half = textWidth(text, bold) / 2;
    return Math.min(Math.max(x, half), w - half);
  };

  // The legend: the racks on one line, what does not fit cut at its end, the whole of it in the bubble; then what a thick line says,
  // on a line of its own when the racks leave it no room.
  const lead = $derived(layout.rows.some((r) => r.lead) ? t('dashboard.parallel.lead') : '');
  const legend = $derived.by(() => {
    const shown: { text: string; color: string }[] = [];
    let room = lw;
    for (const [i, rack] of racks.entries()) {
      const before = (shown.length ? ITEM_GAP : 0) + SWATCH;
      const wide = width(rack);
      if (before + wide > room) {
        if (room - before > 3 * PX) shown.push({ text: fitLines(rack, room - before, font, 1), color: colors[i] });
        else if (shown.length) shown[shown.length - 1].text += ' …';
        room = 0;
        break;
      }
      shown.push({ text: rack, color: colors[i] });
      room -= before + wide;
    }
    const alone = shown.length === 0 || ITEM_GAP + width(`· ${lead}`) > room;
    return { racks: shown, lead: lead && (alone ? fitLines(lead, lw, font, 1) : `· ${lead}`), alone, full: [...racks, lead].filter(Boolean).join(' · ') };
  });
</script>

{#snippet line(r: ParallelRow, strong: boolean)}
  {@const c = tone(r.rack)}
  {#if strong}
    {#each r.paths as d}<path class="rim" {d} />{/each}
  {/if}
  {#each r.paths as d}<path class="plot line" class:strong class:dashed={r.empty} {d} stroke="url(#{uid}-{c})" />{/each}
  {#each r.points as p}
    <circle class="point" class:strong data-testid="parallel-point" data-axis={p.axis} data-value={r.values[p.axis]} cx={p.x} cy={p.y} r={strong || p.alone ? 3.6 : 2} style:fill={colors[c]} />
  {/each}
{/snippet}

<div class="fill" data-testid="dashboard-parallel" data-form={block.form} data-id={block.id}>
  {#if !drawn}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.noPoint')}</p>
  {:else}
    <div class="draw" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
      {#if w > 0 && h > 0}
        <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.parallel.desc')} onpointermove={move} onpointerdown={move} onpointerleave={() => follow(null)}>
          <defs>
            {#each colors as color, i}
              <linearGradient id="{uid}-{i}" gradientUnits="userSpaceOnUse" x1={layout.axes[0].x} y1="0" x2={layout.axes[layout.axes.length - 1].x} y2="0">
                <stop offset="0" style:stop-color="color-mix(in srgb, {color} 60%, #fff)" />
                <stop offset="1" style:stop-color={color} />
              </linearGradient>
            {/each}
          </defs>
          {#each layout.axes as a}
            {@const top = a.zero ? '0' : figure(a.max, chartUnit(a.unit))}
            <g data-testid="parallel-axis" data-measure={a.measure} data-max={a.max}>
              <rect class="plot well" x={a.x - 5} y={layout.top - 3} width="10" height={layout.bottom - layout.top + 6} rx="5" />
              {#each a.lines as l}
                <text class="mu" x={a.x} y={l.y} text-anchor="middle">{l.text}{#if a.cut}<title>{a.title}</title>{/if}</text>
              {/each}
              <text class="max" x={centred(top, a.x)} y={layout.maxY} text-anchor="middle">{top}</text>
              <text class="mu" x={a.x} y={layout.zeroY} text-anchor="middle">0</text>
            </g>
          {/each}
          <g class="lines" class:dim={active >= 0}>
            {#each layout.rows as r (r.name)}
              <g bind:this={shapes[r.name]} data-testid="parallel-object" data-name={r.name} data-rack={r.rack} data-empty={r.empty} data-lead={r.lead} data-pieces={r.paths.length}>
                {#if cluster}
                  <a href={objectPath(cluster, block.object, r.name)} data-testid="parallel-link" aria-label={tipText(r)} onfocus={() => follow(r.name)} onblur={() => follow(null)}>
                    <g class:faint={!r.lead}>{@render line(r, r.lead)}</g>
                  </a>
                {:else}
                  <g class:faint={!r.lead}>{@render line(r, r.lead)}</g>
                {/if}
              </g>
            {/each}
            {#each layout.names as n (n.name)}
              <text class="name" data-testid="parallel-name" x={n.x} y={n.y} text-anchor={n.anchor}>{n.text}{#if n.cut}<title>{n.title}</title>{/if}</text>
            {/each}
          </g>
          {#if active >= 0}
            {@const r = layout.rows[active]}
            <!-- Over everything: the object read, its values, and a wide hidden stroke so that a click near the line opens its page. -->
            <svelte:element this={cluster ? 'a' : 'g'} xmlns="http://www.w3.org/2000/svg" href={cluster ? objectPath(cluster, block.object, r.name) : undefined} tabindex="-1" aria-hidden="true" data-testid="parallel-read" onmousedown={(e: Event) => e.preventDefault()}>
              {#each r.paths as d}<path class="rim" {d} /><path class="line strong" class:dashed={r.empty} {d} stroke="url(#{uid}-{tone(r.rack)})" /><path class="hit" {d} />{/each}
              {#each r.points as p}
                <circle class="point strong" cx={p.x} cy={p.y} r="3.6" style:fill={colors[tone(r.rack)]} />
                <circle class="hit" cx={p.x} cy={p.y} r="6" />
              {/each}
              {#each values as v}
                <text class="value" data-testid="parallel-value" x={v.x} y={v.y} text-anchor={v.anchor}>{v.text}</text>
              {/each}
            </svelte:element>
          {/if}
        </svg>
      {/if}
    </div>
    {#if mode !== 'mini' && legend.full}
      <p class="legend" data-testid="parallel-legend" bind:clientWidth={lw} title={legend.full}>
        {#each legend.racks as r}
          <span><i style:--c={r.color}></i>{r.text}</span>
        {/each}
        {#if legend.lead}<span class:alone={legend.alone}>{legend.lead}</span>{/if}
      </p>
    {/if}
  {/if}
</div>

<style>
  .fill {
    position: relative;
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  .draw {
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }
  svg {
    display: block;
    font-size: var(--t1);
  }
  .well {
    fill: var(--well);
    stroke: var(--border);
  }
  .mu {
    fill: var(--muted);
  }
  .max {
    fill: var(--text);
    font-weight: 600;
  }
  .name,
  .value {
    fill: var(--text);
    font-weight: 600;
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .line {
    fill: none;
    stroke-width: 1.8;
  }
  .line.strong {
    stroke-width: 3.4;
  }
  .dashed {
    stroke-dasharray: 4 4;
  }
  .rim {
    fill: none;
    stroke: var(--surface);
    stroke-width: 7;
  }
  .point.strong {
    stroke: var(--surface);
    stroke-width: 1.2;
  }
  .faint {
    opacity: 0.5;
  }
  .dim {
    opacity: 0.22;
  }
  .hit {
    fill: transparent;
    stroke: transparent;
    stroke-width: 24;
  }
  path.hit {
    fill: none;
  }
  circle.hit {
    stroke: none;
  }
  a {
    cursor: pointer;
    text-decoration: none;
  }
  a:focus {
    outline: none;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s2);
    margin: 0;
    padding-top: var(--s1);
    font-size: var(--t1);
    line-height: 16px;
    white-space: nowrap;
    overflow: hidden;
    color: var(--muted);
  }
  .alone {
    flex-basis: 100%;
  }
  .legend i {
    display: inline-block;
    width: 10px;
    height: 10px;
    margin-right: var(--s1);
    border-radius: 50%;
    background: radial-gradient(circle at 35% 30%, color-mix(in srgb, var(--c) 45%, #fff), var(--c));
  }
</style>
