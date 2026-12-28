<script lang="ts">
  // A band of named lines in a frieze: a title of its own with the names of its columns, then its lines, each with its name at the left and
  // its cells under those names. `front` is drawn over the curves (names, cells, choice), the rest under them. Under 640 px the name stands
  // over its line, with its first cell only.
  import { textWidth, fitMiddle } from '../../../lib/fitText';
  import { TINTS } from '../../../lib/groupDraw';
  import { tip } from '../../../lib/tip';
  import DrawPick from './DrawPick.svelte';
  import DrawPicto from './DrawPicto.svelte';
  import type { FriezeBand, FriezeLane } from './frieze.types';

  let { band, lanes, top, front = false, w, a, narrow, values, x, chosen, onpick }: {
    band: FriezeBand;
    lanes: (FriezeLane & { y: number; h: number })[];
    /** The y of the title. */
    top: number;
    front?: boolean;
    w: number;
    a: number;
    narrow: boolean;
    /** The width kept at the right for the cells. */
    values: number;
    x: (t: number) => number;
    chosen: string;
    onpick: (id: string) => void;
  } = $props();

  const section = $derived(band.section!);
  const BOLD = '600 13px sans-serif';
  // Where each column stands: the `end` ones from the right edge, the `start` ones from the left of the values.
  const places = $derived.by(() => {
    const wide = section.cols.map((c, i) => Math.max(66, textWidth(c.words, '13px sans-serif') + (c.paint ? 13 : 0) + 12, ...lanes.map((l) => textWidth(l.cells?.[i]?.words ?? '', BOLD) + 12)));
    let left = w - values + 16, right = w - 14;
    const out = section.cols.map((c, i) => {
      if (c.align !== 'start') return { x: 0, anchor: 'end' };
      const at = left;
      left += wide[i];
      return { x: at, anchor: 'start' };
    });
    for (let i = out.length - 1; i >= 0; i--) {
      if (section.cols[i].align === 'start') continue;
      out[i].x = right;
      right -= wide[i];
    }
    return out;
  });
  const nameRoom = $derived(narrow ? w - 110 : a - 56);
  /** The magnifying glass of a line that opens: after its name, over neither name nor figure. */
  const glass = (l: (typeof lanes)[number]) => ({ x: (narrow ? a : 48) + textWidth(fitMiddle(l.name, nameRoom, BOLD), BOLD) + 14, y: narrow ? l.y - 9 : l.y + l.h / 2 - (l.sub && l.h >= 33 ? 8 : 0), name: l.name });
</script>

{#if !front}
  {@const tx = narrow ? a : 14}
  <DrawPicto name={band.icon} x={tx} y={top + 1} size={20} />
  <g use:tip={band.tip ?? (narrow ? (section.tip ?? section.note ?? '') : (section.tip ?? ''))}>
    <text class="b" x={tx + (narrow ? 26 : 34)} y={top + 16} font-size="15">{fitMiddle(band.name, narrow ? w - 58 - textWidth(section.cols[0]?.words ?? '', '13px sans-serif') : w - values - 58, '600 15px sans-serif')}</text>
  </g>
  {#if !narrow && section.note}
    <text class="m halo" x={Math.max(a, 48 + textWidth(band.name, '600 15px sans-serif') + 14)} y={top + 16}>{section.note}</text>
  {/if}
  {#each section.cols as c, i (i)}
    {#if !narrow || i === 0}
      {@const at = narrow ? { x: w - 14, anchor: 'end' } : places[i]}
      <text class="m" x={at.x + (c.paint && at.anchor === 'start' ? 13 : 0)} y={top + 16} text-anchor={at.anchor}>{c.words}</text>
      {#if c.paint}
        <rect x={at.anchor === 'start' ? at.x : at.x - textWidth(c.words, '13px sans-serif') - 14} y={top + 7} width="9" height="9" rx="2.5" fill={TINTS[c.paint]} />
      {/if}
    {/if}
  {/each}
  {#each lanes as l (l.id)}
    {@const y = l.y - (narrow ? 18 : 0)}
    {@const h = l.h + (narrow ? 18 : 0)}
    <!-- One veil at a time: the two on each other turn grey. -->
    {#if chosen === l.id}
      <rect class="veil" x="7" {y} width={w - 14} height={h} rx="9" />
    {:else if l.warn}
      <rect class="warned" x="7" {y} width={w - 14} height={h} rx="9" />
    {/if}
    {#if l.gap}
      {@const width = Math.max(0, x(l.gap.to) - a)}
      <rect x={a} y={l.y + 1} {width} height={Math.max(0, l.h - 2)} rx="4" fill="url(#gd-missing)" opacity="0.55" />
      {#if width > textWidth(l.gap.words, '13px sans-serif') + 12}<text class="m halo" x={a + width / 2} y={l.y + l.h / 2 + 4.5} text-anchor="middle">{l.gap.words}</text>{/if}
    {/if}
  {/each}
{:else}
  {#each lanes as l (l.id)}
    {#if l.pickable}
      <DrawPick label={l.name} pressed={chosen === l.id} zoom={l.zoom ? glass(l) : undefined} onpick={() => onpick(l.id)} data-testid="frieze-{l.id}" data-anchor={band.anchor} data-objet={l.objet}>{@render line(l)}</DrawPick>
    {:else}
      <g data-testid="frieze-{l.id}" data-anchor={band.anchor} data-objet={l.objet}>{@render line(l)}</g>
    {/if}
  {/each}
{/if}

{#snippet line(l: (typeof lanes)[number])}
  {@const y = l.y - (narrow ? 18 : 0)}
  {@const h = l.h + (narrow ? 18 : 0)}
  {@const sub = !narrow && l.h >= 33 ? l.sub : undefined}
  {@const c = l.y + l.h / 2}
  {@const name = narrow ? l.y - 5 : sub ? c - 3 : c + 4.5}
  {@const said = fitMiddle(l.name, nameRoom, BOLD)}
  <rect x="7" {y} width={w - 14} height={h} rx="9" fill="transparent" />
  <g use:tip={[said !== l.name ? l.name : '', sub ? '' : l.sub, l.tip].filter(Boolean).join(' : ')}>
    <text class={l.rest ? 'm' : 'b'} x={narrow ? a : 48} y={name}>{said}</text>
  </g>
  {#if sub}
    <text class={l.warn ? 'b warn' : 'm'} x="48" y={c + 13}>{fitMiddle(sub, nameRoom, l.warn ? BOLD : '13px sans-serif')}</text>
  {/if}
  {#each l.cells ?? [] as cell, i (i)}
    {#if section.cols[i] && (!narrow || i === 0)}
      {@const at = narrow ? { x: w - 14, anchor: 'end' } : places[i]}
      <text class="{cell.muted ? 'm' : 'b'} {cell.tone ?? ''}" x={at.x} y={narrow ? name : c + 4.5} text-anchor={at.anchor}>{cell.words}</text>
    {/if}
  {/each}
  {#if chosen === l.id}<rect class="chosen" x="7" {y} width={w - 14} height={h} rx="9" />{/if}
{/snippet}

<style>
  .warned {
    fill: color-mix(in srgb, var(--warn) 7%, transparent);
    stroke: var(--warn);
    stroke-width: 1.25;
  }
  .veil {
    fill: color-mix(in srgb, var(--accent) 4%, transparent);
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
    pointer-events: none;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
</style>
