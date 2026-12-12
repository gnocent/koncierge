<script lang="ts">
  // The frieze of the period of the band: a line per kind of operation declared, one for the reassignments of Koncierge, one for the
  // stretches of changes of replicas that no job explains (outside Koncierge). A click on a bar of an operation opens it below; the
  // arrow of a reassignment goes to its screen.
  import type { MoveJob, Operation, OperationList, SeenGroup } from '../../lib/api';
  import { shortDate } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { KINDS, kindLabel, place, tickLabel, ticks } from '../../lib/operations';
  import { tip } from '../../lib/tip';

  let {
    list,
    from,
    to,
    open,
    shown,
    href,
    jobHref,
    jobReportHref,
    seenHref,
  }: {
    list: OperationList;
    from: number;
    to: number;
    /** The operation opened below, to mark its bar. */
    shown?: number;
    open: (id: number) => void;
    href: (id: number) => string;
    jobHref: (id: number) => string;
    /** The report of the job, here (the bar itself goes to the reassignments). */
    jobReportHref?: (id: number) => string;
    seenHref: (from: number) => string;
  } = $props();

  // The drawing keeps the pixels of the page (no scaling), so the texts keep the size of the tokens.
  let measured = $state(760);
  const W = $derived(Math.max(360, measured));
  const X0 = 150;
  const ROW = 40;
  const x = (ms: number) => X0 + place(ms, from, to) * (W - X0 - 4);
  const ops = $derived(list.operations ?? []);
  const jobs = $derived(list.jobs ?? []);
  const outside = $derived(list.outside ?? []);
  const seen = $derived(list.seen ?? []);
  const kinds = $derived(KINDS.filter((k) => ops.some((o) => o.kind === k)));
  // Rows: the kinds in use (at least one line « declared »), the jobs and the stretches outside when there are some.
  const rows = $derived<{ id: string; label: string }[]>([
    ...(kinds.length ? kinds.map((k) => ({ id: k, label: kindLabel(k) })) : [{ id: 'declared', label: t('operation.gantt.row.declared') }]),
    { id: 'moves', label: t('operation.gantt.row.moves') },
    { id: 'seen', label: t('operation.gantt.row.seen') },
    { id: 'outside', label: t('operation.gantt.row.outside') },
  ]);
  // The labels of the restarts seen: the first lane is the one beside the bar, kept only when the label meets neither the bar before nor the bar after;
  // otherwise it goes under the row, on the first lane where it meets no other label (about 7 px a letter). The row grows by a lane's height for each lane.
  const LANE = 13;
  const seenLanes = $derived.by(() => {
    const list = [...seen].filter((g) => visible(g.from, g.to)).sort((a, b) => a.from - b.from);
    const ends: number[] = [];
    const out = new Map<number, number>();
    list.forEach((g, i) => {
      const bars = bar(g.from, g.to);
      const lab = labelAt(bars);
      const w = seenText(g).length * 7;
      const [a, z] = lab.anchor === 'end' ? [lab.x - w, lab.x] : [lab.x, lab.x + w];
      const prev = i > 0 ? bar(list[i - 1].from, list[i - 1].to) : null;
      const next = i < list.length - 1 ? bar(list[i + 1].from, list[i + 1].to) : null;
      const beside = (!prev || a > prev.x + prev.w + 4) && (!next || z + 4 < next.x) && (ends[0] === undefined || ends[0] + 4 < a);
      let k = 0;
      if (!beside) {
        k = 1;
        while (ends[k] !== undefined && ends[k] + 4 >= a) k++;
      }
      ends[k] = z;
      out.set(g.from, k);
    });
    return { out, extra: Math.max(0, ...out.values()) * LANE };
  });
  const height = $derived(24 + rows.length * ROW + seenLanes.extra);
  const rowY = (id: string) => {
    const i = rows.findIndex((r) => r.id === id);
    return 24 + i * ROW + 8 + (i > rows.findIndex((r) => r.id === 'seen') ? seenLanes.extra : 0);
  };
  const bar = (start: number, end: number | undefined) => {
    const a = x(Math.max(start, from));
    const b = x(Math.min(end && end > 0 ? end : to, to));
    return { x: a, w: Math.max(5, b - a) };
  };
  const visible = (start: number, end: number | undefined) => start < to && (end && end > 0 ? end : to) > from;
  const days = $derived(ticks(from, to));
  // A label goes at the right of its bar, or at its left when the bar is at the end of the line.
  const labelAt = (b: { x: number; w: number }) => (b.x + b.w > W - 220 ? { x: b.x - 4, anchor: 'end' } : { x: b.x + b.w + 4, anchor: 'start' });
  const stateOf = (o: Operation) => o.state;
  const jobText = (j: MoveJob) => t('operation.gantt.job', { id: j.id });
  const empty = $derived(!ops.length && !jobs.length && !outside.length && !seen.length);
  const seenText = (g: SeenGroup) => t('operation.gantt.seen', { brokers: [...new Set(g.restarts.map((r) => r.broker))].join(', ') });
</script>

<svg class="gantt" bind:clientWidth={measured} width="100%" {height} viewBox={`0 0 ${W} ${height}`} role="group" aria-label={t('operation.gantt.title')} data-testid="operation-gantt">
  <g class="gl">
    {#each days as d (d)}
      <line x1={x(d)} y1="18" x2={x(d)} y2={height - 6} />
    {/each}
  </g>
  <g text-anchor="middle">
    {#each days as d (d)}
      <text x={x(d)} y="12">{to - from > 36 * 3600_000 ? shortDate(d) : tickLabel(d)}</text>
    {/each}
  </g>
  {#each rows as r (r.id)}
    <text class="lbl" x="4" y={rowY(r.id) + 12}>{r.label}</text>
  {/each}
  {#each ops.filter((o) => visible(o.started || o.start, o.ended)) as o (o.id)}
    {@const b = bar(o.started || o.start, o.ended)}
    {@const lab = labelAt(b)}
    <a href={href(o.id)} onclick={(e) => { e.preventDefault(); open(o.id); }} data-testid="operation-bar" data-operation={o.id} data-state={stateOf(o)}>
      <rect class="op {stateOf(o)}" class:picked={shown === o.id} x={b.x} y={rowY(o.kind)} width={b.w} height="16" rx="3" use:tip={t('operation.gantt.bar', { kind: kindLabel(o.kind), state: t(`operation.state.${o.state}` as Key) })} />
      <text x={lab.x} y={rowY(o.kind) + 12} text-anchor={lab.anchor}>{kindLabel(o.kind)}</text>
    </a>
  {/each}
  {#each jobs.filter((j) => visible(j.created, j.ended)) as j (j.id)}
    {@const b = bar(j.created, j.ended)}
    {@const lab = labelAt(b)}
    <a href={jobHref(j.id)} data-testid="operation-job" data-job={j.id}>
      <rect class="job" x={b.x} y={rowY('moves')} width={b.w} height="16" rx="3" />
      <text x={lab.x} y={rowY('moves') + 12} text-anchor={lab.anchor}>{jobText(j)}</text>
    </a>
    {#if jobReportHref && j.ended}
      <a href={jobReportHref(j.id)} data-testid="operation-job-report-open" aria-label={t('operation.gantt.job.report', { id: j.id })}>
        <circle class="job" cx={W - 14} cy={rowY('moves') + 8} r="12" />
        <text x={W - 14} y={rowY('moves') + 12} text-anchor="middle">i</text>
      </a>
    {/if}
  {/each}
  {#each seen.filter((g) => visible(g.from, g.to)) as g (g.from)}
    {@const b = bar(g.from, g.to)}
    {@const lab = labelAt(b)}
    <a href={seenHref(g.from)} data-testid="operation-seen" data-from={g.from}>
      <rect class="seen" class:open={!g.to} x={b.x} y={rowY('seen')} width={b.w} height="16" rx="3" use:tip={t('operation.gantt.seen.title')} />
      <text x={lab.x} y={rowY('seen') + 12 + (seenLanes.out.get(g.from) ?? 0) * LANE} text-anchor={lab.anchor} data-lane={seenLanes.out.get(g.from) ?? 0}>{seenText(g)}</text>
    </a>
  {/each}
  {#each outside.filter((o) => visible(o.from, o.to)) as o, i (i)}
    {@const b = bar(o.from, o.to)}
    {@const lab = labelAt(b)}
    <g data-testid="operation-outside">
      <rect class="out" x={b.x} y={rowY('outside')} width={b.w} height="16" rx="3" />
      <text x={lab.x} y={rowY('outside') + 12} text-anchor={lab.anchor}>{t('operation.gantt.outside', { n: o.count })}</text>
    </g>
  {/each}
  <line class="now" x1={x(to)} y1="18" x2={x(to)} y2={height - 6} />
</svg>
{#if list.outside_missing}<p class="muted small" data-testid="operation-outside-missing">{t('operation.gantt.outside.missing')}</p>{/if}
{#if list.jobs_more}<p class="muted small" data-testid="operation-jobs-more">{t('operation.gantt.jobs.more')}</p>{/if}
{#if list.seen_journal_missing}<p class="muted small" data-testid="operation-seen-missing">{t('operation.gantt.seen.missing')}</p>{/if}
{#if list.seen_more}<p class="muted small" data-testid="operation-seen-more">{t('operation.gantt.seen.more', { n: list.seen_more })}</p>{/if}
{#if empty}<p class="muted small" data-testid="operation-gantt-empty">{t('operation.gantt.empty')}</p>{/if}
<div class="key">
  <span><i class="ended"></i>{t('operation.gantt.key.ended')}</span>
  <span><i class="active"></i>{t('operation.gantt.key.active')}</span>
  <span><i class="programmed"></i>{t('operation.gantt.key.programmed')}</span>
  <span><i class="job"></i>{t('operation.gantt.key.moves')}</span>
  <span><i class="seen"></i>{t('operation.gantt.key.seen')}</span>
  <span><i class="out"></i>{t('operation.gantt.key.outside')}</span>
</div>

<style>
  .gantt {
    display: block;
    width: 100%;
    font-size: var(--t1);
    fill: var(--text);
  }
  .gl line {
    stroke: var(--border);
    stroke-width: 1;
  }
  text {
    fill: var(--text);
  }
  .lbl {
    fill: var(--muted);
  }
  a {
    cursor: pointer;
  }
  a:focus-visible {
    outline: 2px solid var(--text);
  }
  .op.ended {
    fill: var(--ok);
  }
  .op.active {
    fill: var(--role-moving);
  }
  .op.programmed {
    fill: none;
    stroke: var(--role-moving);
    stroke-dasharray: 3 2;
  }
  .op.picked {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .job {
    fill: var(--series-1);
  }
  .seen {
    fill: var(--warn);
  }
  .seen.open {
    fill-opacity: 0.55;
  }
  .out {
    fill: none;
    stroke: var(--muted);
    stroke-dasharray: 3 2;
  }
  .now {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-top: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .key i {
    display: inline-block;
    width: 0.8rem;
    height: 0.6rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
    vertical-align: middle;
  }
  .key .ended {
    background: var(--ok);
  }
  .key .active {
    background: var(--role-moving);
  }
  .key .programmed {
    border: 1px dashed var(--role-moving);
  }
  .key .job {
    background: var(--series-1);
  }
  .key .seen {
    background: var(--warn);
  }
  .key .out {
    border: 1px dashed var(--muted);
  }
</style>
