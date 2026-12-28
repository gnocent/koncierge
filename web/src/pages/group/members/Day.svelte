<script lang="ts">
  // What was produced for the object and what it read over the period, the gap in red, the rebalances as marks, what was not collected
  // hatched. 227 px, as the column.
  import Pending from '../Pending.svelte';
  import type { Cells } from '../../../lib/fil';
  import { area, between, type Shape } from '../../../lib/groupDraw';
  import { sizeOf, type GroupModel, type Row, type Sums } from '../../../lib/groupModel';
  import { per, when } from '../../../lib/groupSay';
  import { reading, span as stretch } from '../../../lib/readout';
  import { t } from '../../../lib/i18n';
  import { said as rateSaid } from '../activity/read';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';

  // `sums`: the columns of the object when its rows have none (a large consumer group).
  let { model, rows, title, rebalances, sums }: { model: GroupModel; rows: Row[]; title: string; rebalances: number[]; sums?: Sums } = $props();
  const of = $derived(sums ?? { rows, partitions: rows.length });

  const W = 227;
  const H = 50;

  // A column where one of the partitions is not measured is not measured: a part of the sum would read as a drop.
  const sum = (of: (r: Row) => Cells): Cells =>
    Array.from({ length: model.win.cols }, (_, i) => {
      const v = rows.map((r) => of(r)[i]);
      return v.some((x) => x === null || x === undefined) ? null : (v as number[]).reduce((a, x) => a + x, 0);
    });
  const produced = $derived(sums?.producedCells ?? sum((r) => r.producedCells));
  const read = $derived(sums?.readCells ?? sum((r) => r.readCells));
  const known = $derived(read.filter((v) => v !== null).length > 1);
  const plot = $derived({ x0: 0, x1: W, base: H - 1, k: (H - 6) / Math.max(0.001, ...produced.map((v) => v ?? 0), ...read.map((v) => v ?? 0)) });
  const span = $derived(model.win.cols * model.win.step);
  const marks = $derived(rebalances.filter((s) => s >= model.win.from && s <= model.win.from + span).map((s) => ({ s, x: ((s - model.win.from) / span) * W })));
  const holes = $derived.by(() => {
    const out: { x: number; w: number }[] = [];
    const step = W / model.win.cols;
    read.forEach((v, i) => {
      if (v !== null) return;
      const last = out.at(-1);
      if (last && Math.abs(last.x + last.w - i * step) < 0.01) last.w += step;
      else out.push({ x: i * step, w: step });
    });
    return out.filter((h) => h.w > 5);
  });
  const said = (i: number) => ({
    when: stretch((model.win.from + i * model.win.step) * 1000, model.win.step * 1000),
    lines: [
      { key: 'produced', colour: 'var(--series-1)', name: t('gmembersTab.day.produced'), ...rateSaid(produced[i], sizeOf(of, 'produced', i)) },
      { key: 'read', colour: 'var(--series-2)', name: t('gmembersTab.day.read'), ...rateSaid(read[i], sizeOf(of, 'read', i)) },
    ],
  });
  const period = $derived(
    model.cut ? t('gmembersTab.day.since', { time: when(model.since, model.now) }) : span > 48 * 3600 ? t('gmembersTab.day.days', { n: Math.round(span / 86400) }) : t('gmembersTab.day.hours', { n: Math.round(span / 3600) }),
  );
</script>

{#snippet shapes(list: Shape[], fill: string, stroke: string, curve?: string)}
  {#each list as s (s.line)}
    <path d={s.fill} style:fill />
    <path data-curve={curve} d={s.line} fill="none" style:stroke stroke-width="1.5" stroke-linejoin="round" />
  {/each}
{/snippet}

{#if model.curves || known}
  <div class="day" data-testid="group-members-day">
    <h5><svg width="18" height="18" aria-hidden="true"><Pic name="people" x={0} y={0} size={18} /></svg><span>{title}</span></h5>
    <p>{period}<i></i>{t('gmembersTab.day.produced')}<i class="read"></i>{t('gmembersTab.day.read')}</p>
    {#if model.curves}
      <div style:position="relative" style:width="{W}px" style:height="{H}px"><Pending failed={model.curves === 'failed'} /></div>
    {:else}
    <svg width={W} height={H} viewBox="0 0 {W} {H}" role="img" aria-label={title} use:reading={{ n: model.win.cols, top: 0, bottom: H, read: said }}>
      {@render shapes(between(read, produced, plot), 'url(#gd-unread)', 'var(--series-1)')}
      {@render shapes(area(read, plot), 'url(#mem-read)', 'var(--series-2)', 'read')}
      {#each holes as h (h.x)}
        <rect x={h.x} y="2" width={h.w - 1} height={H - 4} rx="4" fill="url(#gd-missing)" />
        {#if h.w > 110}<text x={h.x + h.w / 2} y={H / 2 + 4.5} text-anchor="middle">{t('gmembersTab.sign.unmeasured')}</text>{/if}
      {/each}
      {#each marks as m (m.s)}
        <line class="mark" x1={m.x} x2={m.x} y1="0" y2={H}><title>{t('gmembersTab.day.rebalance', { time: when(m.s, model.now) })}</title></line>
      {/each}
      <line class="rule" x1="0" x2={W} y1={H - 0.5} y2={H - 0.5} />
    </svg>
    {/if}
  </div>
{/if}

<style>
  .day {
    margin-top: var(--s3);
    padding-top: var(--s3);
    border-top: 1px solid var(--border);
  }
  h5 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s1);
    font-size: var(--t3);
  }
  h5 span {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  p {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
  i {
    width: 12px;
    height: 3px;
    margin-left: var(--s2);
    border-radius: var(--r1);
    background: var(--series-1);
  }
  i.read {
    background: var(--series-2);
  }
  svg {
    display: block;
    font-size: var(--t2);
  }
  text {
    fill: var(--muted);
  }
  .rule {
    stroke: var(--border-strong);
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1;
    stroke-dasharray: 3 3;
  }
</style>
