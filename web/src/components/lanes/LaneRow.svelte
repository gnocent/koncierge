<script lang="ts">
  // One row of the open lane: its rule, its sign, its name, how many, how many of them went wrong and how many have no answer.
  import { fitMiddle } from '../../lib/fitText';
  import { num } from '../../lib/format';
  import type { Picto } from '../../lib/pictos';
  import DrawPick from '../group/draw/DrawPick.svelte';
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import Glyph from './Glyph.svelte';
  import type { TallCtx } from './types';

  let { ctx, y, h, icon, name, total, bad, unsure, pick }: {
    ctx: TallCtx;
    y: number;
    h: number;
    icon: Picto;
    name: string;
    total: number | null;
    bad?: number;
    unsure?: number;
    /** Where the name of the row can be chosen; `zoom`: what a second click shows alone. */
    pick?: { pressed: boolean; onpick: () => void; zoom?: string };
  } = $props();

  const mid = $derived(y + h / 2);
  const counted = $derived((total === null ? 1 : num(total).length) * 7.2);
  const flags = $derived([{ tone: 'refused' as const, ink: 'bad', n: bad ?? 0 }, { tone: 'warn' as const, ink: 'warn', n: unsure ?? 0 }].filter((f) => f.n));
  const wide = (n: number) => num(n).length * 7.2 + 18;
  const gone = $derived(flags.reduce((s, f) => s + wide(f.n), 0));
  const at = $derived(ctx.names - 6 - counted - gone - 6);
  const shown = $derived(fitMiddle(name, ctx.names - 62 - counted - gone, '13px sans-serif'));
</script>

<g data-testid="lane-row">
  <line x1="24" x2={ctx.x1} y1={y} y2={y} />
  {#snippet named()}
    <DrawPicto name={icon} x={26} y={mid - 8} />
    <text x="50" y={mid + 4.5} class:b={pick?.pressed}>
      {#if shown !== name}<title>{name}</title>{/if}{shown}
    </text>
  {/snippet}
  {#if pick}
    <DrawPick label={name} pressed={pick.pressed} onpick={pick.onpick} zoom={pick.zoom ? { x: 20, y: mid - 9, name: pick.zoom } : undefined} data-testid="lane-row-pick">
      <rect class="hit" x="22" y={y + 1} width={Math.max(0, at - 24)} height={Math.max(0, h - 2)} />
      {@render named()}
    </DrawPick>
  {:else}
    {@render named()}
  {/if}
  <text class="m" x={ctx.names - 6} y={mid + 4.5} text-anchor="end">{total === null ? '–' : num(total)}</text>
  {#each flags as f, i (f.tone)}
    {@const x = at + (i ? wide(flags[0].n) : 0)}
    <Glyph tone={f.tone} x={x + 5} y={mid} r={4.5} />
    <text class="b {f.ink}" x={x + 13} y={mid + 4.5}>{num(f.n)}</text>
  {/each}
</g>

<style>
  line {
    stroke: var(--border);
  }
  .hit {
    fill: transparent;
  }
</style>
