<script lang="ts">
  // The body of a block of the form marimekko: one column per topic, as wide as its size; in it one cell per broker (or per rack),
  // a shade of the colour of its rack. A broker far above the equal share of its rack is outlined; a column whose sizes are missing
  // or old is hatched and gives no percentage. The cell under the pointer is outlined and the other columns fade; a click on a column
  // opens its topic (the list of the topics for the column of the others). The layout is dashboardMarimekko.ts.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value } from '../../lib/chart';
  import { FONT_SIZE, layoutMarimekko, percent, type MarimekkoCell, type MarimekkoColumn, type MarimekkoRack } from '../../lib/dashboardMarimekko';
  import { objectHref, objectPath } from '../../lib/dashboardPage';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { locale } from '../../lib/format';
  import { rackPaint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { hideTip, showTip } from '../../lib/tip';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `mk${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let face = $state('sans-serif');
  $effect(() => {
    if (box) face = getComputedStyle(box).getPropertyValue('--font').trim() || face;
  });
  const font = $derived(`${FONT_SIZE}px ${face}`);
  const size = (v: number) => value(v, 'bytes');

  const marimekko = $derived(data.marimekko);
  const byRack = $derived(marimekko?.by === 'rack');
  // A part that is a rack is already named by the label of its row.
  const emptyText = (names: string[]) => (byRack ? t('dashboard.marimekko.emptyRack') : t('dashboard.marimekko.emptyParts', { list: names.join(', ') }));
  const othersText = (n: number) => t('dashboard.marimekko.others', { n });
  const layout = $derived(layoutMarimekko(marimekko, { w, h }, { measure: (s) => textWidth(s, font), emptyText }));

  // Each rack has the colour it has in the physical view (by its rank among all the racks of the cluster, which the parts name); its cells are
  // pale, one in two a little deeper. Amber is for a broker that holds twice its share at least.
  const racks = $derived([...new Set((marimekko?.parts ?? []).map((p) => p.rack).filter(Boolean))].sort());
  const colour = (rack: string) => rackPaint(rack, racks);
  const fills = $derived(
    (marimekko?.parts ?? []).map((p, i, all) => ({ colour: colour(p.rack), shade: all.slice(0, i).filter((q) => q.rack === p.rack).length % 2 ? 24 : 15 })),
  );
  const twice = (c: MarimekkoCell) => (c.times ?? 0) >= 2;

  const titleOf = (c: MarimekkoColumn) => (c.name === '' ? othersText(c.others.length) : c.name);
  /** The line of the empty parts of a rack; a count when the list is too long, for a number is never cut. */
  function emptyLine(r: MarimekkoRack): string {
    const all = emptyText(r.empty);
    return textWidth(all, font) <= layout.labelWidth ? all : t('dashboard.marimekko.emptyCount', { n: r.empty.length });
  }
  /** The head has the width of its column: the others are then their number alone, a name is cut, and the bubble says it whole. */
  function headOf(c: MarimekkoColumn): string {
    const title = titleOf(c);
    if (c.name === '') return textWidth(title, font) > c.nameWidth ? `+${c.others.length}` : title;
    return fitMiddle(title, c.nameWidth, font);
  }
  const textY = (c: MarimekkoCell) => c.y + c.h / 2 + 3.5;

  let over = $state<{ column: string; part: number | null } | null>(null);
  function enter(el: Element, column: string, part: number | null, text: string) {
    over = { column, part };
    showTip(el, text);
  }
  function leave(el: Element) {
    over = null;
    hideTip(el);
  }

  const cluster = $derived(block.clusters[0] ?? '');
  const hrefOf = (c: MarimekkoColumn) => (c.name === '' ? objectHref(block, cluster) : objectPath(cluster, 'topic', c.name));
  const partName = (name: string) => name || t('dashboard.marimekko.noRack');
  const partOf = (c: MarimekkoCell) =>
    byRack ? partName(c.name) : `${t('dashboard.marimekko.broker', { name: c.name })}${c.rack ? ` (${c.rack})` : ''}`;
  /** What a column adds to its figures: why they are partial, and the topics it gathers. */
  function notes(c: MarimekkoColumn): string[] {
    const lines = c.gap ? [t(`dashboard.marimekko.gap.${c.gap}`)] : [];
    for (const name of c.others) lines.push(`${name} : ${size(marimekko?.topics.find((x) => x.name === name)?.bytes ?? 0)}`);
    return lines;
  }
  const columnTip = (c: MarimekkoColumn) => [`${titleOf(c)} · ${size(c.bytes)}`, ...notes(c)].join('\n');
  function cellTip(c: MarimekkoColumn, cell: MarimekkoCell): string {
    const head = `${titleOf(c)} · ${partOf(cell)} · ${size(cell.bytes)}${c.gap ? '' : `, ${percent(cell.share)}`}`;
    const hot = !cell.hot
      ? []
      : [
          cell.times === null
            ? t('dashboard.marimekko.hotAtLeast', { n: (1.5).toLocaleString(locale()) })
            : t('dashboard.marimekko.hot', { n: cell.times.toLocaleString(locale(), { maximumFractionDigits: 1 }) }),
        ];
    return [head, ...hot, ...notes(c)].join('\n');
  }
  /** The sentence of the link of a column: its size and, when its sizes are complete, the part that holds the most. */
  function said(c: MarimekkoColumn): string {
    const head = `${titleOf(c)} · ${size(c.bytes)}`;
    if (c.gap) return `${head} · ${t(`dashboard.marimekko.gap.${c.gap}`)}`;
    // A topic whose sizes are all read and null has no cell.
    if (!c.cells.length) return head;
    const top = c.cells.reduce((a, b) => (b.bytes > a.bytes ? b : a));
    const key = byRack ? 'dashboard.marimekko.heaviestRack' : 'dashboard.marimekko.heaviestBroker';
    return `${head} · ${t(key, { name: byRack ? partName(top.name) : top.name, pct: percent(top.share) })}`;
  }
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-marimekko" data-form={block.form} data-id={block.id}>
  {#if layout.empty}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.marimekko.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.marimekko')}>
      <defs>
        <pattern id="{uid}-hatch" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="5" style="stroke: var(--text)" stroke-opacity="0.35" stroke-width="1.5" />
        </pattern>
      </defs>
      {#each layout.racks as r}
        {@const top = r.y - (r.lines * 14) / 2 + 11}
        <g data-testid="marimekko-rack" data-rack={r.name}>
          {#if r.name}
            <text class="rack" x={layout.labelX} y={top} text-anchor="end" style="fill: color-mix(in srgb, {colour(r.name)} 75%, var(--text))">{fitMiddle(r.name, layout.labelWidth, `600 ${font}`)}<title>{r.name}</title></text>
            {#if r.share !== null}
              <text class="mu" x={layout.labelX} y={top + 14} text-anchor="end">{Math.round(r.share * 100)} %</text>
            {/if}
          {/if}
          {#if r.empty.length}
            <text class="mu" x={layout.labelX} y={top + 14 * (r.lines - 1)} text-anchor="end">{emptyLine(r)}<title>{emptyText(r.empty)}</title>
              {#each r.empty as b}<tspan data-testid="marimekko-empty-broker" data-broker={b}></tspan>{/each}
            </text>
          {/if}
        </g>
      {/each}
      {#each layout.columns as c (c.name)}
        {@const title = titleOf(c)}
        <a href={hrefOf(c)} aria-label={said(c)} data-testid="marimekko-link">
        <g class:faded={over && over.column !== c.name} data-testid="marimekko-column" data-name={c.name} data-bytes={c.bytes} data-gap={c.gap} data-others={c.others.length}>
          {#if c.nameWidth > 0}
            <g role="presentation" onpointerenter={(e) => enter(e.currentTarget, c.name, null, columnTip(c))} onpointerleave={(e) => leave(e.currentTarget)}>
              <text x={c.x + c.w / 2} y={c.nameY} text-anchor="middle">{headOf(c)}</text>
              {#if !c.narrow}<text class="mu" x={c.nameX} y={c.nameY + 15} text-anchor="middle">{size(c.bytes)}</text>{/if}
            </g>
          {/if}
          {#each c.cells as cell (cell.part)}
            {@const name = cell.showName && !byRack}
            <g data-testid="marimekko-cell" data-part={cell.name} data-bytes={cell.bytes} data-hot={cell.hot}>
              <!-- The tip hangs from the cell itself: the listeners are on it, the texts and the hatch let the pointer through. -->
              <rect role="presentation" onpointerenter={(e) => enter(e.currentTarget, c.name, cell.part, cellTip(c, cell))} onpointerleave={(e) => leave(e.currentTarget)} class="plot" class:hot={twice(cell)} class:on={over?.column === c.name && over.part === cell.part} x={cell.x} y={cell.y} width={Math.max(1, cell.w)} height={Math.max(0.6, cell.h - 1)} rx="3" style:fill={twice(cell) ? 'color-mix(in srgb, var(--warn) 24%, var(--surface))' : `color-mix(in srgb, ${fills[cell.part].colour} ${fills[cell.part].shade}%, var(--surface))`} style:stroke={twice(cell) ? 'var(--warn)' : `color-mix(in srgb, ${fills[cell.part].colour} 45%, var(--surface))`} />
              {#if c.gap}
                <rect class="over" x={cell.x} y={cell.y} width={Math.max(1, cell.w)} height={Math.max(0.6, cell.h - 1)} rx="2" fill="url(#{uid}-hatch)" />
              {/if}
              {#if name}
                <text class="in" class:hot={twice(cell)} x={cell.pct ? cell.x + 7 : cell.x + cell.w / 2} y={textY(cell)} text-anchor={cell.pct ? 'start' : 'middle'}>{cell.name}</text>
              {/if}
              {#if cell.pct}
                <text class="in" class:hot={twice(cell)} x={name ? cell.x + cell.w - 7 : cell.x + cell.w / 2} y={textY(cell)} text-anchor={name ? 'end' : 'middle'}>{cell.pct}</text>
              {/if}
            </g>
          {/each}
        </g>
        </a>
      {/each}
    </svg>
  {/if}
</div>

<style>
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    position: absolute;
    inset: 0;
    display: block;
  }
  text {
    fill: var(--text);
    font-family: var(--font);
    font-size: var(--t1);
  }
  .mu {
    fill: var(--muted);
  }
  .rack {
    font-weight: 600;
  }
  .in {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
    pointer-events: none;
  }
  text.hot {
    font-weight: 700;
  }
  rect.hot {
    stroke-width: 1.5;
  }
  .over {
    pointer-events: none;
  }
  a {
    cursor: pointer;
    outline: none;
  }
  /* The link holds the whole column: its texts are not underlined. */
  a:hover {
    text-decoration: none;
  }
  .faded {
    opacity: 0.55;
  }
  rect.on,
  a:focus-visible rect.plot {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
