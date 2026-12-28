<svelte:options namespace="svg" />

<script lang="ts">
  // One line of a frieze: what is written above the axis, what is read under it, what is copied from others on top, the usual in a thin line.
  // With `wanted`, a consumer group: what it reads over what is written for it, red above, hatched from the instant it stopped. An unknown
  // column draws nothing; the hatching of what was not collected is the frieze's. `DrawDefs` is on the screen.
  import type { Cells } from '../../../lib/fil';
  import { lineScale, stacked } from '../../../lib/friezeLayout';
  import { area, between, tint, TINTS } from '../../../lib/groupDraw';
  import type { FriezeTools } from './frieze.types';

  let { F, y, h, k, up, low, over, usualUp, usualLow, wanted, stoppedAt, late = false, layers, past, keys = {} }: {
    F: FriezeTools;
    y: number;
    h: number;
    /** A scale shared with other lines; without it the line takes its own. */
    k?: number;
    up?: Cells;
    low?: Cells;
    /** Copied: stacked on `up`. */
    over?: Cells;
    usualUp?: Cells;
    usualLow?: Cells;
    /** The period compared, above the axis. */
    past?: Cells;
    wanted?: Cells;
    /** In milliseconds. */
    stoppedAt?: number;
    late?: boolean;
    /** Several in one line, the first against the axis: one thin outline each. */
    layers?: { up: Cells; low: Cells }[];
    /** The `key` of each curve in the `read` of the band. */
    keys?: { up?: string; low?: string; wanted?: string; usualUp?: string; usualLow?: string; past?: string };
  } = $props();

  const s = $derived(lineScale(y, h, { up, low, over, usualUp, usualLow, wanted, k, past }));
  const plot = $derived({ x0: F.a, x1: F.b, base: s.base, k: s.k });
  const under = $derived({ ...plot, k: -s.k });
  const thin = $derived(h >= 80 ? 1.25 : 0.9);
  const width = $derived(h >= 80 ? 1.75 : 1.4);

  // The first column a stopped group no longer reads, or none.
  const cut = $derived.by(() => {
    if (!wanted || stoppedAt === undefined) return -1;
    const from = F.x(stoppedAt);
    return wanted.findIndex((_, i) => F.mid(i) >= from);
  });
  const kept = (l: Cells) => (cut < 0 ? l : l.map((v, i) => (i < cut ? v : null)));
  const stuck = $derived(wanted && cut >= 0 ? wanted.map((v, i) => (i >= cut && v !== null ? 0 : null)) : []);

  const outlines = (pick: (q: { up: Cells; low: Cells }) => Cells) => (layers ?? []).slice(0, -1).map((_, j) => layers!.slice(0, j + 1).map(pick).reduce((a, b) => stacked(a, b)));
</script>

{#if wanted}
  {@const read = low ?? []}
  {#each between(kept(read), kept(wanted), plot) as p, i (i)}
    <path d={p.fill} fill="url(#gd-unread)" />
    {#if late}<path d={p.line} fill="none" stroke={TINTS.bad} stroke-width="1.25" stroke-linejoin="round" />{/if}
  {/each}
  {#each between(stuck, stuck.length ? wanted : [], plot) as p, i (i)}
    <path d={p.fill} fill="url(#gd-stuck)" />
    <path d={p.line} fill="none" stroke={TINTS.bad} stroke-width="1.25" stroke-linejoin="round" />
  {/each}
  {@render F.curve(kept(read), s.base, s.k, 1, { paint: 'read', width, key: keys.low })}
  <!-- What is written for it is a fill alone: the ring stands on its crest. -->
  {#if keys.wanted}{#each area(kept(wanted), plot) as p, i (i)}<path data-curve={keys.wanted} d={p.line} fill="none" />{/each}{/if}
  {#if usualUp}
    {#each area(usualUp, plot) as p, i (i)}<path class="usual" data-curve={keys.usualUp} d={p.line} stroke-width={thin} />{/each}
  {/if}
{:else}
  {#if over && up}
    {#each between(up, stacked(up, over), plot) as p, i (i)}
      <path d={p.fill} fill={tint('plain', 'bed')} />
      <path d={p.line} fill="none" stroke={TINTS.plain} stroke-width="1.25" stroke-linejoin="round" />
    {/each}
  {/if}
  {#if up}{@render F.curve(up, s.base, s.k, 1, { paint: 'produced', width, key: keys.up })}{/if}
  {#if low?.some((v) => v)}{@render F.curve(low, s.base, -s.k, 1, { paint: 'read', width, key: keys.low })}{/if}
  {#each outlines((q) => q.up) as cells, j (j)}
    {#each area(cells, plot) as p, i (i)}<path d={p.line} fill="none" stroke={TINTS.produced} stroke-width="0.6" />{/each}
  {/each}
  {#each outlines((q) => q.low) as cells, j (j)}
    {#each area(cells, under) as p, i (i)}<path d={p.line} fill="none" stroke={TINTS.read} stroke-width="0.6" />{/each}
  {/each}
  {#if usualUp}
    {#each area(usualUp, plot) as p, i (i)}<path class="usual" data-curve={keys.usualUp} d={p.line} stroke-width={thin} />{/each}
  {/if}
  {#if usualLow}
    {#each area(usualLow, under) as p, i (i)}<path class="usual" data-curve={keys.usualLow} d={p.line} stroke-width={thin} />{/each}
  {/if}
{/if}
{#if past}
  {#each area(past, plot) as p, i (i)}<path class="past" data-curve={keys.past} d={p.line} />{/each}
{/if}
{@render F.base(s.base)}

<style>
  .past {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.25;
  }
  .usual {
    fill: none;
    stroke: var(--text);
    stroke-opacity: 0.65;
    stroke-linejoin: round;
  }
</style>
