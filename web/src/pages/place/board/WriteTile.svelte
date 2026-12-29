<script lang="ts">
  // What the tile of a broker draws on the axis Write, between its sentence and its foot: the time of a write in large figures, then one column
  // per step (queue, leader, copies, response) on the scale shared by the whole screen, a pictogram under each. A small tile keeps the columns.
  // What is not measured is hatched, never 0.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { WRITE_STEPS, type WriteStep } from '../../../lib/api/writes';
  import { duration, stepSaid } from '../../../lib/writes/said';
  import type { WriteDraw } from './writeDraw';

  interface Props { d: WriteDraw; big: boolean; /** The tile. */ x: number; y: number; w: number; h: number; /** The room of the columns: sides, top and bottom of the room the tile leaves. */ x0: number; x1: number; top: number; bottom: number }
  let { d, big, x, y, w, h, x0, x1, top, bottom }: Props = $props();

  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const PICTO = { queue: 'queue', leader: 'disk', copies: 'copies', response: 'reply' } as const;
  const W = $derived(x1 - x0);
  const cw = $derived(Math.min(30, W / 5.4));
  const pas = $derived((W - cw) / 3);
  // A big tile that is not tall (1280 px of width): the pictograms give up their row, the tips still name each column.
  const roomy = $derived(big && bottom - 21 - (top + 27) >= 36);
  const head = $derived(!big ? top : roomy ? top + 27 : top + 22);
  const foot = $derived(!big ? bottom : roomy ? bottom - 21 : bottom - 1);
  const H = $derived(Math.max(0, foot - head));
  const hatched = $derived(d.look !== 'steps');
  const radius = $derived(big ? 4 : 2);
  const bar = (v: number | undefined) => Math.max(big ? 1.6 : 1.4, (H * Math.min(1, (v ?? 0) / d.scale)));
  const tipOf = (step: WriteStep) => t('wr.col.tip', { step: stepSaid(step, words) ?? '', ms: duration(d.b?.steps?.[step]) ?? '–' });
  const total = $derived(d.look === 'none' ? '–' : (duration(d.b?.mean_ms) ?? '–'));
</script>

{#if d.awaited}<rect class="wash" data-testid={`board-write-awaited-${d.b?.id}`} {x} {y} width={w} height={h} rx={w > 60 ? 8 : 6} fill="url(#wr-wash)" />{/if}
{#if big}<text class="dur through" class:warn={d.b?.state === 'slow'} class:none={d.look === 'none'} x={x0} y={top + 14} data-testid={`board-write-total-${d.b?.id}`}>{total}</text>{/if}
{#if H > 8}
  {#each WRITE_STEPS as step, i (step)}
    {@const cx = x0 + i * pas}
    {@const fault = d.fault === step}
    {#if hatched}
      <rect class="hatch" x={cx} y={head} width={cw} height={H} rx={radius} fill="url(#wr-hatch)" data-testid={`board-write-col-${d.b?.id}-${step}`} data-look="hatched" />
    {:else}
      {@const v = d.b?.steps?.[step]}
      {@const bh = bar(v)}
      <g use:tip={tipOf(step)} data-testid={`board-write-col-${d.b?.id}-${step}`} data-look={fault ? 'fault' : 'step'}>
        <rect class="track" x={cx} y={head} width={cw} height={H} rx={radius} />
        {#if v !== undefined && v !== null}<rect class="fill" class:fault x={cx} y={foot - bh} width={cw} height={bh} rx={Math.min(radius, bh / 2)} fill={fault ? 'url(#wr-warn)' : 'url(#wr-step)'} stroke-width={bh < 3 ? 0.6 : 1} />{/if}
      </g>
    {/if}
    {#if roomy}<DrawPicto name={PICTO[step]} x={cx + cw / 2 - 7.5} y={foot + 4} size={15} />{/if}
  {/each}
{/if}

<style>
  text {
    fill: var(--text);
  }
  .through {
    pointer-events: none;
  }
  .dur {
    font-size: var(--t4);
    font-weight: 600;
  }
  .dur.warn {
    fill: var(--warn-ink);
  }
  .dur.none {
    fill: var(--muted);
  }
  .wash {
    pointer-events: none;
  }
  .track {
    fill: var(--border);
    opacity: 0.45;
  }
  .fill {
    stroke: var(--series-1);
  }
  .fill.fault {
    stroke: var(--warn);
  }
  .hatch {
    stroke: var(--border-strong);
    stroke-width: 0.8;
  }
</style>
