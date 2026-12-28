<script lang="ts">
  // A strip of heat: one paint per column, the neighbours of the same paint in one piece (`cut`: the pieces, already made). A long pale chip
  // edged with its colours; a thin one is a stroke and keeps them whole. A texture (not collected, not moving) stays as it is.
  import { strips } from '../../../lib/groupDraw';

  type Piece = { x: number; w: number; paint: string };
  let { paints = [], cut, x0, x1, y, h, r = 3 }: { paints?: string[]; cut?: Piece[]; x0: number; x1: number; y: number; h: number; r?: number } = $props();
  const uid = $props.id();
  const clip = `gd-strip-${uid}`;
  const thin = $derived(h < 7);
  const pieces = $derived((cut ?? strips(paints, x0, x1)).map((p) => ({ ...p, pale: !thin && !p.paint.startsWith('url') })));
  /** The top, the bottom, and the side of a piece that ends the strip. */
  const edge = (p: Piece, i: number) =>
    `M${p.x} ${y}h${p.w}M${p.x} ${y + h}h${p.w}${i ? '' : `M${x0} ${y}v${h}`}${i < pieces.length - 1 ? '' : `M${x1} ${y}v${h}`}`;
</script>

<clipPath id={clip}><rect x={x0} {y} width={Math.max(0, x1 - x0)} height={h} rx={r} /></clipPath>
<g clip-path={`url(#${clip})`}>
  <!-- A hair of overlap, clipped at the end, hides the seam between two pieces. -->
  {#each pieces as p, i (p.x)}
    <rect x={p.x} {y} width={p.w + 0.4} height={h} fill={p.paint} opacity={p.pale ? 0.46 : 1} />
    {#if p.pale}<path d={edge(p, i)} stroke={p.paint} stroke-width="2.6" />{/if}
  {/each}
</g>
