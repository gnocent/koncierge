<script lang="ts">
  // The share of what comes that the object reads, column by column over the period: when it fell, and by how much. 227 px, as the column.
  import Pending from '../Pending.svelte';
  import { lateTone } from '../../../lib/groupHolder';
  import { area, between, type Shape } from '../../../lib/groupDraw';
  import type { GroupModel, Sums } from '../../../lib/groupModel';
  import { t } from '../../../lib/i18n';
  import { hour, part } from '../../../lib/groupSay';
  import { reading } from '../../../lib/readout';
  import { when } from './read';

  /** `of`: the sums of a machine or of a member. */
  let { model, of, mark }: { model: GroupModel; of: Sums; mark: number | null } = $props();

  const W = 227;
  const BASE = 66;

  const shares = $derived(
    Array.from({ length: model.win.cols }, (_, i) => {
      const a = of.producedCells[i];
      const b = of.readCells[i];
      return !a || b === null || b === undefined ? null : b / a;
    }),
  );
  const top = $derived(Math.max(1, ...shares.map((v) => v ?? 0)));
  const k = $derived(44 / top);
  const all = $derived(BASE - k);
  const plot = $derived({ x0: 0, x1: W, base: BASE, k });
  const now = $derived(part(of.read, of.produced));
  const read = (i: number) => {
    const v = shares[i];
    return { when: when(model.win, i), lines: [{ key: 'share', colour: 'var(--series-2)', name: t('gactivity.line.share'), value: v === null ? null : part(v, 1) }] };
  };
  const x = $derived(mark === null ? null : Math.max(0, ((mark - model.win.from) / (model.win.cols * model.win.step)) * W));
</script>

{#snippet shapes(list: Shape[], fill: string, stroke: string, curve?: string)}
  {#each list as s (s.line)}
    <path d={s.fill} fill={`url(#${fill})`} />
    <path data-curve={curve} d={s.line} fill="none" {stroke} stroke-width="1.5" stroke-linejoin="round" />
  {/each}
{/snippet}

<p>{t('gactivity.fall')}</p>
<div class="plot">
{#if model.curves}<Pending failed={model.curves === 'failed'} />{/if}
<svg width={W} height="86" viewBox="0 0 {W} 86" role="img" aria-label={t('gactivity.fall')} use:reading={{ n: model.win.cols, x1: W, top: 0, bottom: BASE, read }}>
  <rect class="hit" x="0" y="0" width={W} height={BASE} />
  <line class="rule" x1="0" x2={W} y1={all} y2={all} />
  {@render shapes(between(shares, shares.map((v) => (v === null ? null : Math.max(1, v))), plot), 'gd-unread', 'var(--bad)')}
  {@render shapes(area(shares, plot), 'gd-read-up', 'var(--series-2)', 'share')}
  <line class="rule" x1="0" x2={W} y1={BASE} y2={BASE} />
  {#if x !== null}<line class="mark" x1={x} x2={x} y1={all} y2={BASE + 4} />{/if}
  <text class="m" x="0" y={BASE - top * k - 6}>{top > 1.25 ? t('gactivity.fall.most', { p: part(top, 1) }) : part(1, 1)}</text>
  {#if top > 1.25 && !(x !== null && x < 130)}<text class="m" x="0" y="83">{t('gactivity.fall.line')}</text>{/if}
  <text class="b {lateTone(of) ?? ''}" x={W} y={BASE - top * k - 6} text-anchor="end">{now}</text>
  {#if x !== null}<text class="m" x={Math.min(200, Math.max(20, x))} y="83" text-anchor="middle">{hour(mark!)}</text>{/if}
</svg>
</div>

<style>
  .plot {
    position: relative;
  }
  p {
    margin: 0 0 var(--s1);
    color: var(--muted);
  }
  svg {
    display: block;
    overflow: visible;
    font-size: var(--t2);
  }
  .hit {
    fill: transparent;
  }
  .rule {
    stroke: var(--border-strong);
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .m {
    fill: var(--muted);
  }
  .b {
    fill: var(--text);
    font-weight: 600;
  }
  .b.bad {
    fill: var(--bad-ink);
  }
  .b.warn {
    fill: var(--warn-ink);
  }
</style>
