<script lang="ts">
  // Nobody reads the topic: the place of a reader, empty, partition by partition, what that keeps and what each one takes.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { bytes } from '../../../lib/format';
  import { span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { Facts } from './facts';
  import type { Frame } from './frame';

  let { f, facts, ids, sizes, copies }: {
    f: Frame;
    facts: Facts;
    /** The partitions, in order. */
    ids: number[];
    /** One copy of each, bytes, in the order of `ids`; absent: not known (a view at a date). */
    sizes?: (number | undefined)[];
    copies?: number;
  } = $props();

  const y = $derived(f.head.y + f.head.h + 14);
  const h = $derived(f.foot - 14 - y);
  const c = $derived(y + h / 2);
  const p = $derived(h / Math.max(1, ids.length));
  const inset = $derived(Math.min(2, p / 6));
  const x0 = $derived(f.scale.x(facts.limit?.age ?? f.scale.span));
  const mid = $derived((x0 + f.cols.a1) / 2);
  const copy = $derived(sizes?.every((v) => v !== undefined) ? (sizes as number[]).reduce((a, v) => a + v, 0) : undefined);
  const most = $derived(Math.max(1, ...(sizes ?? []).map((v) => v ?? 0)));
  const wide = $derived(f.cols.h1 - f.cols.read - 62);
  const said = $derived(facts.limit ? t('tread.alone.kept', { d: span(facts.limit.age) }) : facts.endless ? t('tread.alone.noEnd') : t('tread.alone.any'));
  const big = $derived(copy === undefined || copies === undefined ? null : bytes(copy * copies));
</script>

{#each ids as id, i (id)}
  <rect class="kept" x={x0} y={y + i * p + inset} width={f.cols.a1 - x0} height={Math.max(0.5, p - 2 * inset)} rx={Math.min(4, p / 4)} />
  {#if p >= 13}<text class="m" x={f.cols.a0 - 6} y={y + (i + 0.5) * p + 4} font-size="12" text-anchor="end">p{id}</text>{/if}
{/each}
<g data-testid="consumers-none">
  <rect class="box" x={mid - 150} y={c - 46} width="300" height="92" rx="12" />
  {#if big}<text class="b" x={mid} y={c - 10} font-size="24" text-anchor="middle">{big}</text>{/if}
  <text x={mid} y={c + (big ? 12 : 4)} text-anchor="middle">{said}</text>
  {#if big && copies !== undefined}<text class="m" x={mid} y={c + 31} text-anchor="middle">{tn('tread.alone.copies', copies, { size: bytes(copy) })}</text>{/if}
  <g opacity="0.45"><DrawPicto name="people" x={f.cols.name + 2} y={c - 20} size={24} /></g>
  <text class="b" x={f.cols.name + 35} y={c - 3} font-size="15">{t('tread.alone.nobody')}</text>
  <text class="m" x={f.cols.name + 35} y={c + 16}>{t('tread.alone.none')}</text>
</g>
{#if sizes}
  <text class="m" x={f.cols.read} y={y - 6}>{t('tread.alone.taken')}</text>
  {#each sizes as v, i (i)}
    {#if v !== undefined}
      {@const w = (wide * v) / most}
      <rect class="size" x={f.cols.read} y={y + i * p + inset} width={w} height={Math.max(0.5, p - 2 * inset)} rx={Math.min(4, p / 4)} />
      {#if p >= 13}<text x={f.cols.read + w + 8} y={y + (i + 0.5) * p + 4} font-size="12">{bytes(v)}</text>{/if}
    {/if}
  {/each}
{/if}

<style>
  .kept {
    fill: color-mix(in srgb, var(--series-1) 9%, transparent);
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .size {
    fill: color-mix(in srgb, var(--series-1) 22%, transparent);
    stroke: color-mix(in srgb, var(--series-1) 60%, transparent);
    stroke-width: 0.9;
  }
</style>
