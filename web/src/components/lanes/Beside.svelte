<script lang="ts">
  // Before and after a gesture, side by side, one by one: in columns when each is a number, in lines when each has a name. Its height is
  // `panelHeight`. `w`: the pixels it may take.
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import { panelHeight } from './gestures';
  import type { Panel } from './types';

  let { panel, x, y, w }: { panel: Panel; x: number; y: number; w: number } = $props();

  const LINE = 17;
  const FONT = '12px sans-serif';
  const wide = (s: string | undefined) => (s ? textWidth(s, FONT) : 0);
  const line = (i: number) => y + 5 + (i + 0.5) * LINE + 4.2;
  const h = $derived(panelHeight(panel));

  // In columns, those the gesture changed are kept first when there is no room for all.
  const cols = $derived.by(() => {
    if (panel.kind !== 'cols') return undefined;
    const head = Math.max(...panel.head.map(wide)) + 12;
    const fit = Math.max(1, Math.floor((w - head - 8) / 20));
    let spare = fit - panel.cols.filter((c) => c.hit).length;
    const shown = panel.cols.length <= fit ? panel.cols : panel.cols.filter((c) => c.hit || spare-- > 0).slice(0, fit);
    const cut = panel.cols.length - shown.length;
    const each = Math.min(30, (w - head - 8 - (cut ? 28 : 0)) / Math.max(1, shown.length));
    const wn = Math.min(w, Math.max(head + 8 + each * shown.length + (cut ? 28 : 0), panel.rest ? wide(panel.rest) + 22 : 0));
    return { head, shown, cut, each, w: wn };
  });

  const rows = $derived.by(() => {
    if (panel.kind !== 'rows') return undefined;
    const before = Math.max(0, ...panel.rows.map((r) => wide(r.before)));
    const after = Math.max(wide(t('lanes.same')), ...panel.rows.map((r) => wide(r.after)));
    const name = Math.max(40, Math.min(Math.max(0, ...panel.rows.map((r) => wide(r.name))) + 2, w - before - after - 55));
    const bx = x + 9 + name + 12;
    return { name, bx, ax: bx + before + 24, w: Math.min(w, name + before + after + 55), shown: panel.rows.map((r) => ({ ...r, said: fitMiddle(r.name, name + 2, FONT) })) };
  });
</script>

<g class="beside" data-testid="lane-panel">
  <rect class="paper" {x} {y} width={(cols ?? rows)!.w} height={h} rx="8" />
  {#if cols && panel.kind === 'cols'}
    {#each panel.head as word, j (j)}<text class="m" x={x + 9} y={line(j)} font-size="12">{word}</text>{/each}
    {#each cols.shown as c, i (c.name)}
      {@const cx = x + cols.head + (i + 0.5) * cols.each}
      {#if c.hit}<rect class="hit" x={cx - cols.each / 2 + 0.5} y={y + 3} width={cols.each - 1} height={3 * LINE + 4} rx="5" />{/if}
      {#each [c.name, c.before, c.after] as v, j (j)}
        <text class={c.hit ? (j === 1 ? 'b bad' : 'b') : 'm'} x={cx} y={line(j)} font-size="12" text-anchor="middle">{v}</text>
      {/each}
    {/each}
    {#if cols.cut}<text class="m" x={x + cols.w - 8} y={line(0)} font-size="12" text-anchor="end">+{cols.cut}</text>{/if}
    {#if panel.rest}<text class="m" x={x + 9} y={line(3)} font-size="12">{panel.rest}</text>{/if}
  {:else if rows && panel.kind === 'rows'}
    {#each rows.shown as r, i (r.name)}
      {@const at = line(i)}
      {#if r.state !== 'same'}<rect class="ground {r.state}" x={x + 3} y={at - 12.7} width={rows.w - 6} height={LINE} rx="5" />{/if}
      <text class:m={r.state === 'same'} x={x + 9} y={at} font-size="12">
        {#if r.said !== r.name}<title>{r.name}</title>{/if}{r.said}
      </text>
      <text class="m" x={rows.bx} y={at} font-size="12">{r.before}</text>
      {#if r.state === 'same'}
        <text class="m" x={rows.ax - 14} y={at} font-size="12">{t('lanes.same')}</text>
      {:else}
        <path class="arrow {r.state}" d="M{rows.ax - 17} {at - 4}h9m-3.5 -3.5l3.5 3.5l-3.5 3.5" />
        <text class={r.state === 'refused' ? 'b bad' : 'b'} x={rows.ax} y={at} font-size="12">{r.after}</text>
      {/if}
    {/each}
    {#if panel.rest}<text class="m" x={x + 9} y={line(panel.rows.length) + 4} font-size="12">{panel.rest}</text>{/if}
  {/if}
</g>

<style>
  .paper {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .hit {
    fill: color-mix(in srgb, var(--ok) 9%, var(--surface));
    stroke: var(--ok);
  }
  .ground.changed {
    fill: var(--accent-soft);
  }
  .ground.other {
    fill: color-mix(in srgb, var(--muted) 10%, var(--surface));
  }
  .ground.refused {
    fill: color-mix(in srgb, var(--bad) 9%, var(--surface));
  }
  .arrow {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .arrow.refused {
    stroke: var(--bad);
  }
</style>
