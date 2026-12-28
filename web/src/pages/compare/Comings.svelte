<script lang="ts">
  // Before and after, when only topics came and went: those gone since the first date facing those arrived since.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import type { DiffList } from '../../lib/api';
  import { fitMiddle } from '../../lib/fitText';
  import { num } from '../../lib/format';
  import { t, tnk } from '../../lib/i18n';

  let { deleted, created, brokers, href }: { deleted: DiffList<string>; created: DiffList<string>; brokers: number; href: (name: string, gone: boolean) => string } = $props();

  /** Names drawn on a side; past it, the box says how many more. */
  const MOST = 12;
  const CELL = 46;
  const GAP = 60;

  let width = $state(0);
  const w = $derived(Math.max(660, width));
  const family = typeof document === 'undefined' ? 'sans-serif' : getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const bold = `600 13px ${family}`;
  const half = $derived((w - GAP) / 2);
  const cellW = $derived((half - 40) / 2);

  const sides = $derived(
    [
      { gone: true, list: deleted, x: 0 },
      { gone: false, list: created, x: half + GAP },
    ].map((s) => ({ ...s, names: (s.list.items ?? []).slice(0, MOST), more: s.list.total - Math.min(MOST, s.list.items?.length ?? 0) })),
  );
  const lines = $derived(Math.max(1, ...sides.map((s) => Math.ceil(s.names.length / 2))));
  const boxH = $derived(48 + lines * (CELL + 12) + (sides.some((s) => s.more > 0) ? 22 : 0));
  const height = $derived(26 + boxH + 30);
</script>

<div class="scroll" bind:clientWidth={width} data-testid="compare-comings">
  <svg width={w} {height} viewBox="0 0 {w} {height}" role="group" aria-label={t('comparep.axis.topic')}>
    {#each sides as s (s.gone)}
      <text class="m" x={s.x} y="16">{t(s.gone ? 'comparep.comings.gone' : 'comparep.comings.came')}</text>
      <Zone x={s.x} y={26} w={half} h={boxH} tint={s.gone ? 'rackn' : 'rack0'} icon="messages" title={tnk(s.gone ? 'comparep.deleted' : 'comparep.created', s.list.total, { n: num(s.list.total) })} />
      {#each s.names as name, i (name)}
        {@const x = s.x + 16 + (i % 2) * (cellW + 10)}
        {@const y = 68 + Math.floor(i / 2) * (CELL + 12)}
        <a href={href(name, s.gone)}>
          <title>{name}</title>
          <rect class="cell" class:gone={s.gone} {x} {y} width={cellW} height={CELL} rx="9" />
          <DrawPicto name="messages" x={x + 10} y={y + CELL / 2 - 8} />
          <text class={s.gone ? 'm' : 'b'} x={x + 36} y={y + CELL / 2 + 4}>{fitMiddle(name, cellW - 44, bold)}</text>
        </a>
      {/each}
      {#if s.more > 0}<text class="m" x={s.x + 16} y={26 + boxH - 10}>{tnk('comparep.comings.more', s.more, { n: num(s.more) })}</text>{/if}
    {/each}
    <path class="way" d="M{half + 18} {26 + boxH / 2}h24m-9 -8l9 8l-9 8" />
    <text class="m" x="0" y={height - 8}>{tnk('comparep.comings.same', brokers, { n: num(brokers) })}</text>
  </svg>
</div>

<style>
  .scroll {
    overflow-x: auto;
  }
  svg {
    display: block;
  }
  svg :global(text) {
    fill: var(--text);
    font-size: var(--t2);
  }
  svg :global(text.b) {
    font-weight: 600;
  }
  svg :global(text.m) {
    fill: var(--muted);
  }
  .cell {
    fill: var(--surface);
    stroke: var(--rack-1);
    stroke-width: 1.2;
  }
  .cell.gone {
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
  a:focus-visible .cell {
    fill: var(--accent-soft);
    stroke-width: 2.5;
  }
  .way {
    fill: none;
    stroke: var(--border);
    stroke-width: 2;
  }
</style>
