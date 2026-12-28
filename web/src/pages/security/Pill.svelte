<script lang="ts">
  // An account or a row, by name: cut in the middle, said whole in its bubble. `note`: the second word, at the right (refused, from a machine).
  // `y` is its middle.
  import { fitMiddle } from '../../lib/fitText';
  import { TINTS, tint as paint, type Tint } from '../../lib/groupDraw';
  import { tip } from '../../lib/tip';

  let {
    x,
    y,
    w,
    h = 24,
    text,
    note,
    tint = 'rackn',
    refused = false,
    on = false,
    dim = false,
    bubble,
  }: { x: number; y: number; w: number; h?: number; text: string; note?: string; tint?: Tint; refused?: boolean; on?: boolean; dim?: boolean; bubble?: string } = $props();

  const look = $derived<Tint>(refused ? 'bad' : tint);
  // The room of the note, estimated: 6.5 units a letter at 12 px.
  const noted = $derived(note ? note.length * 6.5 + 2 : 0);
  const name = $derived(fitMiddle(text, w - 16 - (note ? noted + 8 : 0), '700 13px sans-serif'));
</script>

<g use:tip={bubble ?? (note ? `${text} : ${note}` : text)} class:dim>
  <rect class="paper" {x} y={y - h / 2} width={w} height={h} rx="5" />
  <rect class:on {x} y={y - h / 2} width={w} height={h} rx="5" fill={paint(look, 'chip')} stroke={TINTS[look]} stroke-width="1.2" />
  <text class="b" x={x + 9} y={y + 4.5} font-size="13">{name}</text>
  {#if note}<text class={refused ? 'b bad' : ''} x={x + w - 8} y={y + 4} font-size="12" text-anchor="end">{note}</text>{/if}
</g>

<style>
  .paper {
    fill: var(--surface);
  }
  .on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .dim {
    opacity: 0.22;
  }
</style>
