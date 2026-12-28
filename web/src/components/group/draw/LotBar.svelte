<script lang="ts">
  // The bar of a value within the band of its neighbours: the band from `lo` to `hi` in pale grey, a thin line at `mid`. What goes beyond
  // `hi` is amber when the value is out `over`; an amber edge when it is out `under`; dashed when it is estimated; hatched when unknown.
  // Its paints come from `DrawDefs`; the words are the caller's.
  import { TINTS, tint as paintOf, type Tint } from '../../../lib/groupDraw';

  interface Props { x: number; y: number; w: number; h?: number; v: number | null; max: number; lo?: number; hi?: number; mid?: number; out?: 'over' | 'under'; estimated?: boolean; tint: Tint }

  let { x, y, w, h = 14, v, max, lo, hi, mid, out, estimated = false, tint }: Props = $props();

  const long = (n: number) => (max > 0 ? Math.min(1, Math.max(0, n / max)) * w : 0);
  const over = $derived(out === 'over' && hi !== undefined && v !== null && v > hi);
  const inner = $derived(v === null ? 0 : Math.max(2, long(over ? hi! : v)));
</script>

{#if lo !== undefined && hi !== undefined}
  <rect x={x + long(lo)} {y} width={Math.max(0, long(hi) - long(lo))} height={h} class="band" />
{/if}
{#if v === null}
  <rect {x} y={y + 2} width={w} height={h - 4} rx="3" fill="url(#gd-missing)" />
{:else}
  <rect {x} y={y + 2} width={inner} height={h - 4} rx="3" fill={paintOf(tint, 'chip')} stroke={out === 'under' ? 'var(--warn)' : TINTS[tint]} stroke-width={out === 'under' ? 1.8 : 1.2} stroke-dasharray={estimated ? '3 2.5' : undefined} />
  {#if over}
    <rect x={x + long(hi!)} y={y + 2} width={Math.max(2, long(v) - long(hi!))} height={h - 4} rx="2" fill={paintOf('warn', 'chip')} stroke="var(--warn)" stroke-width="1.2" stroke-dasharray={estimated ? '3 2.5' : undefined} />
  {/if}
{/if}
{#if mid !== undefined}
  <path d="M{x + long(mid)} {y}v{h}" class="mid" />
{/if}

<style>
  .band {
    fill: color-mix(in srgb, var(--muted) 17%, transparent);
  }
  .mid {
    stroke: var(--muted);
    stroke-width: 1.2;
  }
</style>
