<script lang="ts">
  // The form `treemap`: the families of topics as frames, the topics as pale tiles whose surface is the measure, each saying its name, its
  // value and its growth over the window of the block (the layout comes from lib/dashboardTreemap.ts).
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit, VALUE_UNITS } from '../../lib/dashboardChart';
  import { compactNumber } from '../../lib/dashboardFit';
  import { objectPath } from '../../lib/dashboardPage';
  import { layoutTreemap, type TreemapHue, type TreemapTile } from '../../lib/dashboardTreemap';
  import { fitMiddle } from '../../lib/fitText';
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { locale } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let face = $state("sans-serif");
  $effect(() => {
    if (box) face = getComputedStyle(box).getPropertyValue('--font').trim() || face;
  });
  const NAME_PX = 13;
  const SMALL_PX = 12;
  const nameFont = $derived(`600 ${NAME_PX}px ${face}`);
  const smallFont = $derived(`${SMALL_PX}px ${face}`);

  const layout = $derived(w > 0 && h > 0 ? layoutTreemap(data, w, h, block.w) : undefined);
  const cluster = $derived(block.clusters[0] ?? '');
  const plain = $derived(!VALUE_UNITS.includes(chartUnit(data.unit)));
  const brief = (v: number) => (plain ? compactNumber(v, locale()) : figure(v, chartUnit(data.unit)));
  const exact = (v: number) => figure(v, chartUnit(data.unit));
  const win = $derived(t(`dashboard.window.${block.window === 'now' ? '1h' : block.window}` as never));
  const measure = $derived(t(`dashboard.measure.${block.measure}` as never).replace(/\s*\(.*\)$/, '').toLowerCase());
  const percent = (g: number) => {
    const n = Math.round(Math.abs(g) * 100);
    return n === 0 ? '0 %' : `${g < 0 ? '−' : '+'} ${n} %`;
  };

  const paint = $derived(paintOf(inkOf(block.measure)));

  const nameOf = (tile: TreemapTile) => (tile.kind === 'topic' ? tile.name : tile.kind === 'family' ? `${tile.name}.*` : t('dashboard.treemap.others', { n: tile.count }));
  function growthText(tile: TreemapTile): string {
    return tile.growth == null ? t('dashboard.treemap.unknown') : percent(tile.growth);
  }
  function tip(tile: TreemapTile): string {
    if (tile.kind === 'topic') return `${tile.name} · ${exact(tile.value)} · ${growthText(tile)}`;
    const head = `${nameOf(tile)} · ${t('dashboard.treemap.topics', { n: tile.count })}`;
    return `${head} · ${exact(tile.value)} · ${growthText(tile)}`;
  }
  const arrow = (g: number) => `${g >= 0.005 ? '↗' : g <= -0.005 ? '↘' : '→'} ${percent(Math.abs(g)).replace(/^[+−] /, '')}`;
  const grew = (g: number) => t('dashboard.treemap.grew', { growth: arrow(g), window: win });
  // A name on `most` lines, broken after a dot, a dash or an underscore; what does not fit ends in « … ».
  function broken(name: string, avail: number, most: number): string[] {
    const fits = (x: string) => fitMiddle(x, avail, nameFont) === x;
    const ended = (x: string) => {
      let head = x;
      while (head.length > 1 && !fits(`${head}…`)) head = head.slice(0, -1);
      return `${head}…`;
    };
    const parts: string[] = name.match(/[^.\-_ ]*[.\-_ ]?/g)?.filter(Boolean) ?? [name];
    // The « * » of a family says nothing alone on its line.
    if (parts.length > 1 && parts[parts.length - 1].length < 2) parts.splice(-2, 2, parts.slice(-2).join(''));
    const out: string[] = [];
    let k = 0;
    while (k < parts.length && out.length < most) {
      let line = parts[k++];
      while (k < parts.length && fits(line + parts[k])) line += parts[k++];
      const last = out.length === most - 1 && k < parts.length;
      out.push(last || !fits(line) ? ended(last ? line + parts.slice(k).join('') : line) : line);
    }
    return out;
  }
  // What a tile writes: the name first; the value then the growth only under a name.
  function lines(tile: TreemapTile): { name: string[]; value?: string; growth?: string } {
    const avail = tile.w - 12;
    const fits = (s: string) => fitMiddle(s, avail, smallFont) === s;
    const most = Math.min(3, Math.floor((tile.h - 6) / 15));
    const named = tile.w >= 48 && tile.h >= 30;
    if (!named) return { name: [] };
    const name = broken(nameOf(tile), avail, most);
    const left = tile.h - 6 - 15 * name.length;
    const val = brief(tile.value);
    const value = left >= 15 && fits(val) ? val : undefined;
    const growth = value && left >= 31 && tile.growth != null ? [grew(tile.growth), arrow(tile.growth)].find(fits) : undefined;
    return { name, value, growth };
  }
  // The edge of a tile says a strong growth: amber from 15 % over the window, red from 100 %.
  const edgeOf = (tile: TreemapTile) => (tile.hue === 3 ? 'var(--bad)' : tile.hue === 2 ? 'var(--warn)' : undefined);
  // The tiles that have no name are counted, with what they hold together and what the server folded.
  const unnamed = $derived.by(() => {
    const list = (layout?.tiles ?? []).filter((x) => x.kind === 'others' || !lines(x).name.length);
    const n = list.reduce((a, x) => a + x.count, 0);
    return n ? tn('dashboard.treemap.unnamed', n, { value: brief(list.reduce((a, x) => a + x.value, 0)) }) : '';
  });
  const legend = $derived.by(() => {
    if (!layout) return { text: '', full: '' };
    const mention = layout.unmeasured > 0 ? t('dashboard.treemap.unmeasured', { n: layout.unmeasured }) : '';
    const edges = t('dashboard.treemap.edges', { window: win });
    const said = (...parts: string[]) => parts.filter(Boolean).join(' · ');
    const full = said(unnamed, edges, t('dashboard.treemap.surface', { measure }), t('dashboard.treemap.hue', { window: win }), mention);
    // Whole sentences only, the most telling ones that hold; all of them are in the bubble.
    const short = t('dashboard.treemap.short', { measure, window: win });
    const shorter = [said(unnamed, edges, short, mention), said(unnamed, edges, mention), said(unnamed, short, mention), said(unnamed, mention)].filter(Boolean);
    const room = w - 8;
    return { full, text: [full, ...shorter].find((x) => fitMiddle(x, room, smallFont) === x) ?? fitMiddle(short, room, smallFont) };
  });
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-treemap" data-block-form={block.form}>
  {#if data.objects.length === 0}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.treemap.empty')}</p>
  {:else if layout}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.treemap.surface', { measure })}>
      {#each layout.frames as f}
        <rect class="frame" x={f.x + 0.5} y={f.y + 0.5} width={Math.max(0, f.w - 1)} height={Math.max(0, f.h - 1)} rx="5" />
        {#if f.titled}<text class="ftitle" x={f.x + 6} y={f.y + 13} font-size={SMALL_PX}>{fitMiddle(f.name, f.w - 12, smallFont)}</text>{/if}
      {/each}
      {#each layout.tiles as tile}
        {@const l = lines(tile)}
        {#snippet body()}
          <rect class="tile" class:others={tile.kind === 'others'} data-testid="treemap-tile" data-kind={tile.kind} data-hue={tile.hue} x={tile.x + 1.5} y={tile.y + 1.5} width={Math.max(0, tile.w - 3)} height={Math.max(0, tile.h - 3)} rx="4" fill={paint.chip} style:stroke={edgeOf(tile) ?? paint.line} class:edged={!!edgeOf(tile)} />
          {#each l.name as line, i}<text class="tname" x={tile.x + 7} y={tile.y + 15 + 15 * i} font-size={NAME_PX}>{line}</text>{/each}
          {#if l.value}<text class="tval" x={tile.x + 7} y={tile.y + 15 + 15 * l.name.length} font-size={SMALL_PX}>{l.value}</text>{/if}
          {#if l.growth}<text class="tval" class:high={(tile.growth ?? 0) >= 0.15} x={tile.x + 7} y={tile.y + 31 + 15 * l.name.length} font-size={SMALL_PX}>{l.growth}</text>{/if}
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
        <text class="leg" x="4" y={layout.legendY + 15} font-size={SMALL_PX}>{legend.text}</text>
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
    fill: none;
    stroke: var(--border);
  }
  .ftitle,
  .leg {
    fill: var(--muted);
  }
  .tile {
    stroke-opacity: 0.55;
    stroke-width: 1;
  }
  .edged {
    stroke-opacity: 1;
    stroke-width: 2;
  }
  .others {
    stroke-dasharray: 4 3;
  }
  .tname,
  .tval {
    fill: var(--text);
    pointer-events: none;
  }
  .tname {
    font-weight: 600;
  }
  .high {
    fill: var(--warn-ink);
    font-weight: 600;
  }
  a:focus-visible {
    outline: none;
  }
  a:focus-visible .tile {
    stroke: var(--accent);
    stroke-opacity: 1;
    stroke-width: 2.5;
  }
  a {
    cursor: pointer;
  }
</style>
