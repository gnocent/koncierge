<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `treemap`: the families of topics as frames, the topics as tiles whose surface is the measure and whose hue is the growth
  // over the window of the block (the layout comes from lib/dashboardTreemap.ts). Drawn in SVG at the size measured for the body.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { compactNumber } from '../../lib/dashboardFit';
  import { objectPath } from '../../lib/dashboardPage';
  import { layoutTreemap, type TreemapHue, type TreemapTile } from '../../lib/dashboardTreemap';
  import { fitMiddle } from '../../lib/fitText';
  import { locale } from '../../lib/format';
  import { t } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `tm${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let mono = $state("ui-monospace, monospace");
  $effect(() => {
    if (box) mono = getComputedStyle(box).getPropertyValue('--mono').trim() || mono;
  });
  const NAME_PX = 12; // the smallest size of the charter
  const SMALL_PX = 12;
  const nameFont = $derived(`${NAME_PX}px ${mono}`);
  const smallFont = $derived(`${SMALL_PX}px ${mono}`);

  const layout = $derived(w > 0 && h > 0 ? layoutTreemap(data, w, h, block.w) : undefined);
  const cluster = $derived(block.clusters[0] ?? '');
  const plain = $derived(!['bytes', 'bytes/s', 'seconds', 'percent', 'messages/s'].includes(chartUnit(data.unit)));
  const brief = (v: number) => (plain ? compactNumber(v, locale()) : figure(v, chartUnit(data.unit)));
  const exact = (v: number) => figure(v, chartUnit(data.unit));
  const win = $derived(t(`dashboard.window.${block.window === 'now' ? '1h' : block.window}` as never));
  const measure = $derived(t(`dashboard.measure.${block.measure}` as never).replace(/\s*\(.*\)$/, '').toLowerCase());
  const percent = (g: number) => {
    const n = Math.round(Math.abs(g) * 100);
    return n === 0 ? '0 %' : `${g < 0 ? '−' : '+'} ${n} %`;
  };

  const BASE: Record<string, string> = { '0': 'var(--series-1)', '1': 'var(--accent-2)', '2': 'var(--warn)', '3': 'var(--bad)', unknown: 'var(--muted)' };
  const HUES: TreemapHue[] = [0, 1, 2, 3, 'unknown'];
  const fill = (hue: TreemapHue) => `url(#${uid}-g${hue})`;

  const nameOf = (tile: TreemapTile) => (tile.kind === 'topic' ? tile.name : tile.kind === 'family' ? `${tile.name}.*` : t('dashboard.treemap.others', { n: tile.count }));
  function growthText(tile: TreemapTile): string {
    return tile.growth == null ? t('dashboard.treemap.unknown') : percent(tile.growth);
  }
  function tip(tile: TreemapTile): string {
    if (tile.kind === 'topic') return `${tile.name} · ${exact(tile.value)} · ${growthText(tile)}`;
    const head = `${nameOf(tile)} · ${t('dashboard.treemap.topics', { n: tile.count })}`;
    return `${head} · ${exact(tile.value)} · ${growthText(tile)}`;
  }
  // What a tile writes: the name (cut in the middle), under it the value and the growth when they fit, the value alone otherwise.
  function lines(tile: TreemapTile): { name?: string; sub?: string; subY: number } {
    const avail = tile.w - 10;
    if (tile.label === 'none' || avail <= 0) return { subY: 0 };
    const fits = (s: string, font: string) => fitMiddle(s, avail, font) === s;
    const val = brief(tile.value);
    const full = tile.growth == null ? val : `${val} · ${percent(tile.growth)}`;
    if (tile.label === 'both') {
      const sub = fits(full, smallFont) ? full : fits(val, smallFont) ? val : undefined;
      return { name: fitMiddle(nameOf(tile) + (tile.kind === 'family' ? ` · ${t('dashboard.treemap.topics', { n: tile.count })}` : ''), avail, nameFont), sub, subY: 28 };
    }
    return { sub: fits(val, smallFont) ? val : undefined, subY: Math.min(tile.h - 4, 13) };
  }
  // The width of a text in a font, by the canvas (the same measure as fitMiddle).
  let ctx: CanvasRenderingContext2D | null | undefined;
  function width(text: string, font: string): number {
    ctx ??= typeof document === 'undefined' ? null : document.createElement('canvas').getContext('2d');
    if (!ctx) return text.length * 7;
    ctx.font = font;
    return ctx.measureText(text).width;
  }
  type Swatch = { hue: TreemapHue; label: string; x: number; labelled: boolean };
  // The legend: the first variant whose text fits whole to the left of the swatches (long text and labelled swatches, short text and
  // labelled swatches, short text and bare swatches); the short text cut in the middle is the last resort.
  const legend = $derived.by(() => {
    if (!layout) return { text: '', full: '', swatches: [] as Swatch[] };
    const labels: [TreemapHue, string][] = [[0, t('dashboard.treemap.stable')], [1, '+ 4 %'], [2, '+ 15 %'], [3, '+ 100 %']];
    const longText = `${t('dashboard.treemap.surface', { measure })} · ${t('dashboard.treemap.hue', { window: win })}`;
    const shortText = t('dashboard.treemap.short', { measure, window: win });
    const mention = layout.unmeasured > 0 ? ` · ${t('dashboard.treemap.unmeasured', { n: layout.unmeasured })}` : '';
    const swatchesOf = (labelled: boolean) => {
      let x = w - 4;
      const out: Swatch[] = [];
      for (const [hue, label] of [...labels].reverse()) {
        x -= labelled ? 14 + Math.ceil(width(label, smallFont)) : 10;
        out.unshift({ hue, label, x, labelled });
        x -= labelled ? 8 : 4;
      }
      return { out, avail: x + (labelled ? 8 : 4) - 12 - 4 };
    };
    const variants: [string, boolean][] = [[longText, true], [shortText, true], [shortText, false]];
    for (const [text, labelled] of variants) {
      const { out, avail } = swatchesOf(labelled);
      if (width(text + mention, smallFont) <= avail) return { text: text + mention, full: text + mention, swatches: out };
      if (width(text, smallFont) <= avail) return { text, full: text + mention, swatches: out };
    }
    const { out, avail } = swatchesOf(false);
    return { text: fitMiddle(shortText, avail, smallFont), full: shortText + mention, swatches: out };
  });
  const hatched = (tile: TreemapTile) => tile.hue === 'unknown' || tile.kind === 'others';
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-treemap" data-block-form={block.form}>
  {#if data.objects.length === 0}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.treemap.empty')}</p>
  {:else if layout}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.treemap.surface', { measure })}>
      <defs>
        {#each HUES as hue}
          <linearGradient id="{uid}-g{hue}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style:stop-color="color-mix(in srgb, {BASE[String(hue)]} 82%, white)" />
            <stop offset="1" style:stop-color={BASE[String(hue)]} />
          </linearGradient>
        {/each}
        <linearGradient id="{uid}-frame" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--surface)" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--muted) 12%, var(--surface))" />
        </linearGradient>
        <pattern id="{uid}-hatch" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="7" stroke="white" stroke-opacity="0.38" stroke-width="2.5" />
        </pattern>
      </defs>
      {#each layout.frames as f}
        <rect class="frame" x={f.x} y={f.y} width={f.w} height={f.h} rx="3" fill="url(#{uid}-frame)" />
        {#if f.titled}<text class="ftitle" x={f.x + 5} y={f.y + 12} font-size={SMALL_PX} font-family={mono}>{fitMiddle(f.name, f.w - 10, smallFont)}</text>{/if}
      {/each}
      {#each layout.tiles as tile}
        {@const l = lines(tile)}
        {#snippet body()}
          <rect data-testid="treemap-tile" data-kind={tile.kind} data-hue={tile.hue} x={tile.x + 1} y={tile.y + 1} width={Math.max(0, tile.w - 2)} height={Math.max(0, tile.h - 2)} rx="2" fill={fill(tile.hue)} />
          {#if hatched(tile)}<rect x={tile.x + 1} y={tile.y + 1} width={Math.max(0, tile.w - 2)} height={Math.max(0, tile.h - 2)} rx="2" fill="url(#{uid}-hatch)" pointer-events="none" />{/if}
          <line class="rim" x1={tile.x + 3} y1={tile.y + 1.5} x2={tile.x + tile.w - 3} y2={tile.y + 1.5} />
          {#if l.name}<text class="tname" x={tile.x + 5} y={tile.y + 14} font-size={NAME_PX} font-family={mono}>{l.name}</text>{/if}
          {#if l.sub}<text class="tval" x={tile.x + 5} y={tile.y + l.subY + (l.name ? 0 : 0)} font-size={SMALL_PX} font-family={mono}>{l.sub}</text>{/if}
          <title>{tip(tile)}</title>
        {/snippet}
        {#if tile.kind === 'topic' && cluster}
          <a href={objectPath(cluster, 'topic', tile.name)} data-testid="treemap-link" aria-label={tip(tile)}>{@render body()}</a>
        {:else}
          <g>{@render body()}</g>
        {/if}
      {/each}
      <g data-testid="treemap-legend">
        <title>{legend.full}</title>
        <text class="leg" x="4" y={layout.legendY + 15} font-size={SMALL_PX} font-family={mono}>{legend.text}</text>
        {#each legend.swatches as s}
          <rect x={s.x} y={layout.legendY + 5} width="10" height="10" rx="2" fill={fill(s.hue)}>{#if !s.labelled}<title>{s.label}</title>{/if}</rect>
          {#if s.labelled}<text class="leg" x={s.x + 14} y={layout.legendY + 14} font-size={SMALL_PX} font-family={mono}>{s.label}</text>{/if}
        {/each}
      </g>
    </svg>
  {/if}
</div>

<style>
  .fill {
    flex: 1;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }
  svg {
    display: block;
  }
  .frame {
    stroke: var(--border);
  }
  .ftitle,
  .leg {
    fill: var(--muted);
  }
  .tname,
  .tval {
    fill: white;
    paint-order: stroke;
    stroke: rgb(0 0 0 / 0.45);
    stroke-width: 2.5px;
    stroke-linejoin: round;
    pointer-events: none;
  }
  .tname {
    font-weight: 600;
  }
  .rim {
    stroke: white;
    stroke-opacity: 0.55;
    stroke-width: 1;
    pointer-events: none;
  }
  a:focus-visible {
    outline: none;
  }
  a:focus-visible rect[data-testid='treemap-tile'] {
    stroke: var(--text);
    stroke-width: 2;
  }
  a {
    cursor: pointer;
  }
</style>
